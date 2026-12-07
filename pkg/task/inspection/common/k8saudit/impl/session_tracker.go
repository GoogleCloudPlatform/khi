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
	"time"

	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
)

// interactiveSessionTracker tracks long-running interactive pod subresource operations keyed by operation ID.
type interactiveSessionTracker struct {
	startedOperations map[string]struct{}
}

// newInteractiveSessionTracker creates a new interactiveSessionTracker with an initialized operation map.
func newInteractiveSessionTracker() *interactiveSessionTracker {
	return &interactiveSessionTracker{
		startedOperations: make(map[string]struct{}),
	}
}

// recordLog stages a point event on subresourcePath for non-streaming, dry-run, or unidentified entries,
// and otherwise writes start and finish revisions onto the child session timeline for fieldSet.OperationID.
func (t *interactiveSessionTracker) recordLog(ctx context.Context, cs *khifilev6.TimelineChangeSet, subresourcePath *khifilev6.TimelinePath, fieldSet *k8saudit.K8sAuditLogFieldSet, timestamp time.Time) {
	if fieldSet.IsDryRun || !fieldSet.LongRunning() || fieldSet.OperationID == "" {
		cs.AddEvent(subresourcePath)
		return
	}

	sessionPath := k8saudit.MustK8sSubresourceSessionTimeline(ctx, subresourcePath, fieldSet.OperationID)
	var requestBody structured.Node
	if fieldSet.Request != nil {
		requestBody = fieldSet.Request.Node
	}

	if fieldSet.IsStarting() {
		t.startedOperations[fieldSet.OperationID] = struct{}{}
		cs.AddRevision(sessionPath, &khifilev6.StagingRevision{
			ChangedTime:  timestamp,
			ResourceBody: requestBody,
			Principal:    fieldSet.Principal,
			VerbType:     fieldSet.Verb,
			StateType:    k8saudit.RevisionStateK8sSessionStarted,
		})
		return
	}

	if _, started := t.startedOperations[fieldSet.OperationID]; !started {
		// Retain the operation ID so duplicate closing entries do not fabricate a second inferred start revision.
		t.startedOperations[fieldSet.OperationID] = struct{}{}
		cs.AddRevision(sessionPath, &khifilev6.StagingRevision{
			ChangedTime:  time.Unix(0, 0),
			ResourceBody: nil,
			Principal:    fieldSet.Principal,
			VerbType:     fieldSet.Verb,
			StateType:    k8saudit.RevisionStateK8sSessionStartedLogNotFound,
		})
	}
	cs.AddRevision(sessionPath, &khifilev6.StagingRevision{
		ChangedTime:  timestamp,
		ResourceBody: requestBody,
		Principal:    fieldSet.Principal,
		VerbType:     k8saudit.VerbSessionFinish,
		StateType:    k8saudit.RevisionStateK8sSessionFinished,
	})
}
