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

package cloudlb_impl

import (
	"context"
	"strings"
	"time"

	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cloudlb"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

var (
	// auditLogIngesterTask ingests Cloud Load Balancing resource audit log metadata and drops substring false positives from Cloud Logging token matching.
	auditLogIngesterTask = inspectiontaskbase.DefineLogIngesterTask(
		cloudlb.AuditLogIngesterTaskID,
		cloudlb.AuditListLogEntriesTaskID.Ref(),
		func(b *coretask.Binder) inspectiontaskbase.LogIngesterFunc {
			targetsInput := coretask.Use(b, auditTargetSetTaskID.Ref())
			baseIngester := gcpcommon.NewGCPOperationLogIngester(cloudlb.LogTypeCloudLBAudit)
			return func(ctx context.Context, l *log.Log) (*khifilev6.LogChangeSet, error) {
				audit, err := gcpcommon.ExtractGCPAuditLog(l.NodeReader)
				if err != nil {
					return nil, err
				}
				if !targetsInput.Get(ctx).matches(parseComputeResourceRef(audit.ResourceName)) {
					return nil, nil
				}
				return baseIngester.ProcessLog(ctx, l)
			}
		},
	)

	// auditLogGrouperTask groups Cloud Load Balancing audit logs by canonical scope/resourceType/name so logs using project numbers and project IDs stay together.
	auditLogGrouperTask = inspectiontaskbase.DefineLogGrouperTask(
		cloudlb.AuditLogGrouperTaskID,
		cloudlb.AuditListLogEntriesTaskID.Ref(),
		func(b *coretask.Binder) inspectiontaskbase.LogGrouperFunc {
			return groupAuditLog
		},
	)

	// auditLogToTimelineMapperTask maps Cloud Load Balancing resource audit logs onto project/location/resourceType/resource timelines and child operation timelines.
	auditLogToTimelineMapperTask = inspectiontaskbase.DefineLogToTimelineMapperTask(
		cloudlb.AuditLogToTimelineMapperTaskID,
		inspectiontaskbase.TimelineMapperInputs{
			LogIngester: cloudlb.AuditLogIngesterTaskID.Ref(),
			GroupedLogs: cloudlb.AuditLogGrouperTaskID.Ref(),
		},
		func(b *coretask.Binder) inspectiontaskbase.TimelineMapper[*auditResourceState] {
			return &auditLogTimelineMapper{
				targets: coretask.Use(b, auditTargetSetTaskID.Ref()),
			}
		},
		inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{
			Title:          "Cloud LB Resource Audit Logs",
			Description:    "Compute Engine activity audit logs and long-running operations for discovered Cloud Load Balancing resources.",
			Order:          3700,
			DefaultEnabled: false,
			Labels: []inspectioncore.FeatureLabel{
				inspectioncore.DomainNetworking,
				gcpcommon.SourceCloudLogging,
				inspectioncore.CostMedium.WithTooltip("Fetch time grows with the number of load balancer resources in the project. Cannot be filtered in Step 3. Use a short time range."),
			},
			Notes: []inspectioncore.FeatureNote{
				noteAlsoUsesCAI,
			},
		}),
	)
)

var _ inspectiontaskbase.TimelineMapper[*auditResourceState] = (*auditLogTimelineMapper)(nil)

type auditLogTimelineMapper struct {
	inspectiontaskbase.SinglePassMapperBase[*auditResourceState]
	targets coretask.Input[*auditResourceTargetSet]
}

type auditResourceState struct {
	opTracker        *gcpcommon.GCPOperationTracker
	pendingManifests map[string]structured.Node
	lastManifest     structured.Node
	hasExisting      bool
}

type auditLogContext struct {
	cs           *khifilev6.TimelineChangeSet
	resourcePath *khifilev6.TimelinePath
	state        *auditResourceState
	audit        *gcpcommon.GCPAuditLogFieldSet
	shortMethod  string
	verb         *pb.Verb
	reqBody      structured.Node
	ts           time.Time
}

func newAuditResourceState() *auditResourceState {
	return &auditResourceState{
		opTracker:        gcpcommon.NewGCPOperationTracker(),
		pendingManifests: make(map[string]structured.Node),
	}
}

// ProcessLogByGroup implements inspectiontaskbase.TimelineMapper.
func (m *auditLogTimelineMapper) ProcessLogByGroup(
	ctx context.Context,
	l *log.Log,
	state *auditResourceState,
) (*khifilev6.TimelineChangeSet, *auditResourceState, error) {
	return mapAuditLog(ctx, l, state, m.targets.Get(ctx))
}

func groupAuditLog(_ context.Context, l *log.Log) string {
	audit, err := gcpcommon.ExtractGCPAuditLog(l.NodeReader)
	if err != nil {
		return "unknown"
	}
	if key := parseComputeResourceRef(audit.ResourceName).canonicalKey(); key != "" {
		return key
	}
	return "unknown"
}

// mapAuditLog maps a single Cloud Load Balancing audit log onto its GCP resource and child operation timelines.
// A nil state initializes fresh per-group state on the first log processed for a resource.
func mapAuditLog(
	ctx context.Context,
	l *log.Log,
	state *auditResourceState,
	targets *auditResourceTargetSet,
) (*khifilev6.TimelineChangeSet, *auditResourceState, error) {
	audit, err := gcpcommon.ExtractGCPAuditLog(l.NodeReader)
	if err != nil {
		return nil, state, err
	}
	ref := parseComputeResourceRef(audit.ResourceName)
	if !targets.matches(ref) {
		return nil, state, nil
	}
	if state == nil {
		state = newAuditResourceState()
	}

	shortMethod := shortAuditMethodName(audit.MethodName)
	var reqBody structured.Node
	if audit.Request != nil {
		reqBody = extractComputeRequestBody(audit.Request, shortMethod)
	}
	ac := &auditLogContext{
		cs:           khifilev6.NewTimelineChangeSet(l),
		resourcePath: cloudlb.MustGCPResourceTimeline(ctx, audit.ProjectID, ref.scope, ref.resourceType, ref.name),
		state:        state,
		audit:        &audit,
		shortMethod:  shortMethod,
		verb:         audit.GuessRevisionVerb(),
		reqBody:      reqBody,
		ts:           l.Timestamp,
	}

	switch {
	case audit.ImmediateOperation():
		ac.applyImmediate()
	case audit.Starting():
		ac.applyStarting(ctx)
	case audit.Ending():
		ac.applyEnding(ctx)
	}
	return ac.cs, state, nil
}

func (ac *auditLogContext) applyImmediate() {
	// Synchronous errors (for example INVALID_ARGUMENT or NOT_FOUND) and pre-LRO admission notices
	// (neither first nor last) must not overwrite the current resource revision.
	if ac.audit.Status > 0 || !(ac.audit.OperationFirst && ac.audit.OperationLast) {
		ac.cs.AddEvent(ac.resourcePath)
		return
	}
	ac.applyCompleted(ac.reqBody)
}

func (ac *auditLogContext) applyStarting(ctx context.Context) {
	if ac.audit.OperationID != "" {
		opPath := gcpcommon.MustGCPOperationTimeline(ctx, ac.resourcePath, ac.shortMethod, ac.audit.OperationID)
		ac.state.opTracker.ProcessOperationLog(ctx, ac.cs, opPath, ac.audit, ac.ts)
		if ac.reqBody != nil {
			ac.state.pendingManifests[ac.audit.OperationID] = ac.reqBody
		}
	}

	switch ac.verb {
	case k8saudit.VerbCreate:
		body := ac.reqBody
		if body == nil {
			body = ac.state.lastManifest
		}
		ac.cs.AddRevision(ac.resourcePath, &khifilev6.StagingRevision{
			VerbType:     k8saudit.VerbCreate,
			StateType:    gcpcommon.RevisionStateGCPResourceProvisioning,
			Principal:    ac.audit.PrincipalEmail,
			ChangedTime:  ac.ts,
			ResourceBody: body,
		})
		ac.state.opTracker.MarkResourceRevision(ac.resourcePath)
	case k8saudit.VerbDelete:
		ac.ensurePriorExisting()
		ac.cs.AddRevision(ac.resourcePath, &khifilev6.StagingRevision{
			VerbType:     k8saudit.VerbDelete,
			StateType:    gcpcommon.RevisionStateGCPResourceDeleting,
			Principal:    ac.audit.PrincipalEmail,
			ChangedTime:  ac.ts,
			ResourceBody: ac.state.lastManifest,
		})
		ac.state.opTracker.MarkResourceRevision(ac.resourcePath)
	default:
		ac.ensurePriorExisting()
		ac.cs.AddEvent(ac.resourcePath)
	}
}

func (ac *auditLogContext) applyEnding(ctx context.Context) {
	wasStarted := ac.audit.OperationID != "" && ac.state.opTracker.HasStarted(ac.audit.OperationID)
	var pendingBody structured.Node
	if ac.audit.OperationID != "" {
		opPath := gcpcommon.MustGCPOperationTimeline(ctx, ac.resourcePath, ac.shortMethod, ac.audit.OperationID)
		ac.state.opTracker.ProcessOperationLog(ctx, ac.cs, opPath, ac.audit, ac.ts)
		pendingBody = ac.state.pendingManifests[ac.audit.OperationID]
		delete(ac.state.pendingManifests, ac.audit.OperationID)
	}
	if pendingBody == nil {
		pendingBody = ac.reqBody
	}

	if ac.audit.Status > 0 {
		ac.applyFailedEnding(wasStarted)
		return
	}

	if !wasStarted {
		switch ac.verb {
		case k8saudit.VerbCreate:
			ac.cs.AddRevision(ac.resourcePath, &khifilev6.StagingRevision{
				VerbType:    k8saudit.VerbCreate,
				StateType:   gcpcommon.RevisionStateGCPResourceProvisioningLogNotFound,
				Principal:   ac.audit.PrincipalEmail,
				ChangedTime: time.Unix(0, 0),
			})
			ac.state.opTracker.MarkResourceRevision(ac.resourcePath)
		case k8saudit.VerbDelete:
			ac.cs.AddRevision(ac.resourcePath, &khifilev6.StagingRevision{
				VerbType:    k8saudit.VerbDelete,
				StateType:   gcpcommon.RevisionStateGCPResourceDeletingLogNotFound,
				Principal:   ac.audit.PrincipalEmail,
				ChangedTime: time.Unix(0, 0),
			})
			ac.state.opTracker.MarkResourceRevision(ac.resourcePath)
		default:
			ac.ensurePriorExisting()
		}
	}

	ac.applyCompleted(pendingBody)
}

func (ac *auditLogContext) applyFailedEnding(wasStarted bool) {
	switch {
	case ac.verb == k8saudit.VerbCreate && wasStarted && !ac.state.hasExisting:
		// Close the transient Provisioning bar so a rejected insert does not look permanently in progress.
		ac.cs.AddRevision(ac.resourcePath, &khifilev6.StagingRevision{
			VerbType:    k8saudit.VerbDelete,
			StateType:   gcpcommon.RevisionStateGCPResourceDeleted,
			Principal:   ac.audit.PrincipalEmail,
			ChangedTime: ac.ts,
		})
	case ac.verb == k8saudit.VerbDelete && wasStarted && ac.state.hasExisting:
		// Restore Existing when a delete LRO fails so the resource does not remain stuck in Deleting.
		ac.cs.AddRevision(ac.resourcePath, &khifilev6.StagingRevision{
			VerbType:     k8saudit.VerbUpdate,
			StateType:    gcpcommon.RevisionStateGCPResourceExisting,
			Principal:    ac.audit.PrincipalEmail,
			ChangedTime:  ac.ts,
			ResourceBody: ac.state.lastManifest,
		})
	default:
		ac.cs.AddEvent(ac.resourcePath)
	}
}

// applyCompleted commits the final resource revision for a succeeded operation; body may be nil when the RPC carries no full spec.
func (ac *auditLogContext) applyCompleted(body structured.Node) {
	if ac.verb == k8saudit.VerbDelete {
		ac.state.hasExisting = false
		ac.state.lastManifest = nil
		ac.cs.AddRevision(ac.resourcePath, &khifilev6.StagingRevision{
			VerbType:    k8saudit.VerbDelete,
			StateType:   gcpcommon.RevisionStateGCPResourceDeleted,
			Principal:   ac.audit.PrincipalEmail,
			ChangedTime: ac.ts,
		})
		ac.state.opTracker.MarkResourceRevision(ac.resourcePath)
		return
	}
	if body != nil {
		ac.state.lastManifest = body
	}
	ac.state.hasExisting = true
	ac.cs.AddRevision(ac.resourcePath, &khifilev6.StagingRevision{
		VerbType:     ac.verb,
		StateType:    gcpcommon.RevisionStateGCPResourceExisting,
		Principal:    ac.audit.PrincipalEmail,
		ChangedTime:  ac.ts,
		ResourceBody: ac.state.lastManifest,
	})
	ac.state.opTracker.MarkResourceRevision(ac.resourcePath)
}

func (ac *auditLogContext) ensurePriorExisting() {
	if ac.state.opTracker.HasResourceRevision(ac.resourcePath) {
		return
	}
	ac.cs.AddRevision(ac.resourcePath, &khifilev6.StagingRevision{
		VerbType:    k8saudit.VerbCreate,
		StateType:   gcpcommon.RevisionStateGCPResourceExistingLogNotFound,
		Principal:   ac.audit.PrincipalEmail,
		ChangedTime: time.Unix(0, 0),
	})
	ac.state.opTracker.MarkResourceRevision(ac.resourcePath)
	ac.state.hasExisting = true
}

func shortAuditMethodName(methodName string) string {
	if idx := strings.LastIndex(methodName, "."); idx >= 0 && idx+1 < len(methodName) {
		return methodName[idx+1:]
	}
	return "unknown"
}

// extractComputeRequestBody returns the request payload without "@type" for methods that carry a resource body.
// Compute Engine audit logs place the operation wrapper in response and emit "@type"-only requests on last=true entries,
// while sub-mutation RPCs such as setLabels or addInstances carry only partial fields that would replace the full spec.
func extractComputeRequestBody(req *structured.NodeReader, shortMethod string) structured.Node {
	if req.Node == nil || req.Node.Type() != structured.MapNodeType {
		return nil
	}
	switch strings.ToLower(shortMethod) {
	case "insert", "create", "update", "patch":
	default:
		return nil
	}
	filtered := structured.NewFieldFilterNode(req.Node, []string{"@type"})
	if filtered.Len() == 0 {
		return nil
	}
	return filtered
}
