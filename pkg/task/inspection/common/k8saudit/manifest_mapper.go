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
	"context"
	"errors"
	"log/slog"
	"runtime"
	"sort"
	"sync"
	"time"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	"github.com/GoogleCloudPlatform/khi/pkg/common/worker"
	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/progress"
	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

const (
	// ChangeEventTypeCreation is the event type when the resource is created or first observed.
	ChangeEventTypeCreation ChangeEventType = iota
	// ChangeEventTypeDeletion is the event type when the resource is deleted.
	ChangeEventTypeDeletion
	// ChangeEventTypeModification is the event type when the resource is modified.
	ChangeEventTypeModification
)

// ChangeEventType is the type of the resource change event for mappers.
type ChangeEventType int

// RelatedGroupSet is a set of log groups that should be processed together.
// For example, it groups a Pod log group and its Subresource (like status or binding) log groups.
type RelatedGroupSet struct {
	// Roles maps role names (e.g., "pod", "binding") to their corresponding log groups.
	Roles map[string]*ResourceManifestLogGroup
}

// MultiGroupLogEvent represents a single merged log event with its associated context.
type MultiGroupLogEvent struct {
	// Log is the log entry associated with the event.
	Log *log.Log
	// GroupRole is the role name of the group this log belongs to (e.g., "pod", "binding").
	GroupRole string
	// ResourceIdentity is the identity of the resource this log belongs to.
	ResourceIdentity *ResourceIdentity
	// EventType is the type of the change event.
	EventType ChangeEventType
	// GroupSet is the related group set this event belongs to.
	GroupSet RelatedGroupSet
}

// ManifestLogToTimelineMapper defines the interface for manifest timeline mappers.
type ManifestLogToTimelineMapper[T any] interface {
	// PassCount returns the number of pre-processing passes.
	PassCount() int
	// ResolveRelatedGroupSets resolves log groups into related group sets to be processed together.
	ResolveRelatedGroupSets(ctx context.Context, groupedLogs ResourceManifestLogGroupMap) ([]RelatedGroupSet, error)
	// PreProcessLog is called during pre-processing passes for each log event.
	PreProcessLog(ctx context.Context, passIndex int, event MultiGroupLogEvent, prevGroupData T) (T, error)
	// ProcessLog is called for each log event to stage timeline changes.
	ProcessLog(ctx context.Context, event MultiGroupLogEvent, prevGroupData T) (*khifilev6.TimelineChangeSet, T, error)
}

// ManifestStatelessMapperBase provides a base implementation for mappers that are both stateless and require a single pass.
type ManifestStatelessMapperBase struct{}

type manifestMapperRunner[T any] struct {
	builder   *khifilev6.Builder
	setting   ManifestLogToTimelineMapper[T]
	passCount int
	errMu     sync.Mutex
	sharedErr error
}

// DefineManifestLogToTimelineMapper defines a timeline mapper task utilizing the ManifestLogToTimelineMapper interface.
//
// It automatically registers K8sAuditLogIngesterTaskID (via coretask.After) and ResourceLifetimeTrackerTaskID (via coretask.Use) on the Binder before calling bind.
// bind is called once at task definition time to declare additional inputs and return the ManifestLogToTimelineMapper[T] instance.
// Because the returned mapper is shared across inspections and concurrent worker goroutines, any per-group mutable state must be stored in T rather than on the mapper struct.
func DefineManifestLogToTimelineMapper[T any](taskID taskid.TaskImplementationID[struct{}], bind func(b *coretask.Binder) ManifestLogToTimelineMapper[T], labelOpts ...coretask.LabelOpt) coretask.Task[struct{}] {
	allLabels := append([]coretask.LabelOpt{
		coretask.ProvidesTag(inspectiontaskbase.TagTimelineMapper),
	}, labelOpts...)

	return inspectiontaskbase.DefineInspectionTask(taskID, func(b *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[struct{}] {
		// Ensure the audit log ingester has populated log metadata before mapping to timelines.
		coretask.After(b, K8sAuditLogIngesterTaskID.Ref())
		groupedLogsInput := coretask.Use(b, ResourceLifetimeTrackerTaskID.Ref())
		setting := bind(b)
		return func(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) (struct{}, error) {
			if taskMode == inspectioncore.TaskModeDryRun {
				slog.DebugContext(ctx, "Skipping task because this is dry run mode")
				return struct{}{}, nil
			}
			return struct{}{}, RunManifestLogToTimelineMapper(ctx, groupedLogsInput.Get(ctx), setting)
		}
	}, allLabels...)
}

// RunManifestLogToTimelineMapper runs setting over groupedLogs for a single inspection execution.
// Conflicting timeline aliases are logged as warnings and skipped so auxiliary alias links cannot abort the inspection.
func RunManifestLogToTimelineMapper[T any](ctx context.Context, groupedLogs ResourceManifestLogGroupMap, setting ManifestLogToTimelineMapper[T]) error {
	builder := khictx.MustGetValue(ctx, inspectioncore.Builder)

	progress.ReportIndeterminate(ctx, "Resolving related group sets...")
	relatedGroupSets, err := setting.ResolveRelatedGroupSets(ctx, groupedLogs)
	if err != nil {
		return err
	}

	tracker := progress.NewTracker(ctx, len(relatedGroupSets), progress.WithUnit("groups"))
	defer tracker.Done()

	runner := &manifestMapperRunner[T]{
		builder:   builder,
		setting:   setting,
		passCount: setting.PassCount(),
	}

	pool := worker.NewPool(runtime.GOMAXPROCS(0))
	for _, groupSet := range relatedGroupSets {
		pool.Run(func() {
			defer tracker.Inc()
			runner.processGroupSet(ctx, groupSet)
		})
	}
	pool.Wait()

	return runner.sharedErr
}

// GetLastBodyReader returns the latest resource body reader for the specified role at the time of this event.
func (e *MultiGroupLogEvent) GetLastBodyReader(role string) (*structured.NodeReader, bool) {
	manifestLog, ok := e.getLastManifestLog(role)
	if !ok || manifestLog.ResourceBodyReader == nil {
		return nil, false
	}
	return manifestLog.ResourceBodyReader, true
}

// getLastManifestLog returns the latest ResourceManifestLog entry for the specified role at the time of this event.
func (e *MultiGroupLogEvent) getLastManifestLog(role string) (*ResourceManifestLog, bool) {
	group, found := e.GroupSet.Roles[role]
	if !found || group == nil {
		return nil, false
	}

	eventTime := e.Log.Timestamp

	// Use binary search to quickly find the first log that is in the future relative to eventTime.
	idx := sort.Search(len(group.Logs), func(i int) bool {
		return group.Logs[i].Log.Timestamp.After(eventTime)
	})

	if idx > 0 {
		return group.Logs[idx-1], true
	}
	return nil, false
}

// PassCount returns 0 as no pre-processing pass is required.
func (ManifestStatelessMapperBase) PassCount() int {
	return 0
}

// PreProcessLog is a no-op pre-processor that returns an empty struct.
func (ManifestStatelessMapperBase) PreProcessLog(ctx context.Context, passIndex int, event MultiGroupLogEvent, prevGroupData struct{}) (struct{}, error) {
	return struct{}{}, nil
}

func (r *manifestMapperRunner[T]) setErr(err error) {
	r.errMu.Lock()
	defer r.errMu.Unlock()
	if r.sharedErr == nil {
		r.sharedErr = err
	}
}

func (r *manifestMapperRunner[T]) hasErr() bool {
	r.errMu.Lock()
	defer r.errMu.Unlock()
	return r.sharedErr != nil
}

func (r *manifestMapperRunner[T]) processGroupSet(ctx context.Context, groupSet RelatedGroupSet) {
	if r.hasErr() {
		return
	}

	state, ok := r.runPreProcessPasses(ctx, groupSet)
	if !ok {
		return
	}

	r.runFinalPass(ctx, groupSet, state)
}

func (r *manifestMapperRunner[T]) runPreProcessPasses(ctx context.Context, groupSet RelatedGroupSet) (T, bool) {
	var state T
	for passIdx := 0; passIdx < r.passCount; passIdx++ {
		for event := range iterateMultiGroupLog(groupSet) {
			if r.hasErr() {
				return state, false
			}
			nextState, err := r.setting.PreProcessLog(ctx, passIdx, event, state)
			if err != nil {
				r.setErr(err)
				return state, false
			}
			state = nextState
		}
	}
	return state, true
}

func (r *manifestMapperRunner[T]) runFinalPass(ctx context.Context, groupSet RelatedGroupSet, state T) {
	for event := range iterateMultiGroupLog(groupSet) {
		if r.hasErr() {
			return
		}
		cs, nextState, err := r.setting.ProcessLog(ctx, event, state)
		if err != nil {
			r.setErr(err)
			return
		}
		state = nextState

		if cs != nil {
			if err := r.flushChangeSet(ctx, cs); err != nil {
				r.setErr(err)
				return
			}
		}
	}
}

func (r *manifestMapperRunner[T]) flushChangeSet(ctx context.Context, cs *khifilev6.TimelineChangeSet) error {
	err := cs.Flush(r.builder.TimelineAccumulator, r.builder.LogAccumulator)
	cs.Release()
	if errors.Is(err, khifilev6.ErrTimelineAliasConflict) {
		slog.WarnContext(ctx, "skipping conflicting timeline alias", "error", err)
		return nil
	}
	return err
}

// iterateMultiGroupLog merges and yields log events from all roles in chronological order.
func iterateMultiGroupLog(groupSet RelatedGroupSet) func(func(MultiGroupLogEvent) bool) {
	return func(fn func(MultiGroupLogEvent) bool) {
		// Track the current scanning cursor index for each active role.
		// Each role's logs slice is already sorted chronologically.
		indices := make(map[string]int)
		roles := make([]string, 0, len(groupSet.Roles))
		for role, group := range groupSet.Roles {
			if group != nil && len(group.Logs) > 0 {
				indices[role] = 0
				roles = append(roles, role)
			}
		}

		for {
			var nextRole string
			var nextTimestamp time.Time
			hasAny := false

			// Find the oldest log across all active roles at the current cursor positions.
			// This performs a multi-way merge sort to yield logs in global chronological order.
			for _, role := range roles {
				idx := indices[role]
				group := groupSet.Roles[role]
				if idx >= len(group.Logs) {
					continue
				}

				logEntry := group.Logs[idx]
				if !hasAny || logEntry.Log.Timestamp.Before(nextTimestamp) {
					nextRole = role
					nextTimestamp = logEntry.Log.Timestamp
					hasAny = true
				}
			}

			if !hasAny {
				break // All logs across all groups have been successfully consumed.
			}

			idx := indices[nextRole]
			targetGroup := groupSet.Roles[nextRole]
			logEntry := targetGroup.Logs[idx]

			// Map raw manifest-level lifetime flags to higher-level change event types.
			eType := ChangeEventTypeModification
			if logEntry.ResourceCreated {
				eType = ChangeEventTypeCreation
			} else if logEntry.ResourceDeleted {
				eType = ChangeEventTypeDeletion
			}

			event := MultiGroupLogEvent{
				Log:              logEntry.Log,
				GroupRole:        nextRole,
				ResourceIdentity: targetGroup.Resource,
				EventType:        eType,
				GroupSet:         groupSet,
			}

			// Advance the cursor for the role we just consumed.
			indices[nextRole]++

			// Yield the merged event to the iteration callback.
			if !fn(event) {
				return
			}
		}
	}
}
