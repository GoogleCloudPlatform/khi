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

package inspectioncore

import (
	"context"
	"time"

	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/model/id"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
)

// TaskInputKeyTimezoneShiftHours is the map key for timezone shift hours in InspectionTaskInput.
const TaskInputKeyTimezoneShiftHours = "timezoneShiftHours"

// IDGenerator is the context key to access the ID generator instance
// used for allocating IDs during inspection execution.
var IDGenerator = typedmap.NewTypedKey[*id.Generator]("khi.google.com/inspection/id-generator")

// InspectionTaskMode is the context key to access the execution mode of the inspection task.
var InspectionTaskMode = typedmap.NewTypedKey[InspectionTaskModeType]("khi.google.com/inspection/task-mode")

// InspectionTaskInput is the context key to access the input parameters for the inspection task.
// It contains a map of parameter names to their values.
var InspectionTaskInput = typedmap.NewTypedKey[map[string]any]("khi.google.com/inspection/task-input")

// InspectionCreationTime is the context key to access the time when user created the inspection.
var InspectionCreationTime = typedmap.NewTypedKey[time.Time]("khi.google.com/inspection/creation-time")

// InspectionSharedMap is the context key to access a shared typed map
// that persists across multiple executions of an inspection task.
// This map maintains its values between task executions and does not reset,
// making it useful for caching previous task results or storing graph-specific data.
var InspectionSharedMap = typedmap.NewTypedKey[*typedmap.TypedMap]("khi.google.com/inspection/task-graph-shared-map")

// GlobalSharedMap is the context key to access a shared typed map across any inspection tasks.
var GlobalSharedMap = typedmap.NewTypedKey[*typedmap.TypedMap]("khi.google.com/inspection/global-shared-map")

// InspectionTaskInspectionID is the context key to access the unique identifier for the current inspection.
// This ID remains the same for all runs within a single inspection session.
var InspectionTaskInspectionID = typedmap.NewTypedKey[string]("khi.google.com/inspection/inspection-id")

// InspectionTaskRunID is the context key to access the unique identifier for the current task run.
// A new run ID is generated each time an inspection task is executed, allowing differentiation
// between multiple executions of the same inspection.
var InspectionTaskRunID = typedmap.NewTypedKey[string]("khi.google.com/inspection/task-run-id")

// CurrentIOConfig is the context key to access the current IO configuration
// for file operations during inspection task execution.
var CurrentIOConfig = typedmap.NewTypedKey[*IOConfig]("khi.google.com/inspection/current-io-config")

// Builder is the context key to access the builder instance
// used for constructing KhiFile during inspection execution.
var Builder = typedmap.NewTypedKey[*khifilev6.Builder]("khi.google.com/inspection/builder")

// TaskRunner is the context key to access the task runner instance
// used for executing tasks during inspection execution.
var TaskRunner = typedmap.NewTypedKey[coretask.TaskRunner]("khi.google.com/inspection/task-runner")

// TracingActive is the context key to access the tracing active flag.
// This flag indicates whether tracing is enabled for the current inspection task.
var TracingActive = typedmap.NewTypedKey[bool]("khi.google.com/inspection/tracing-active")

// InspectionContext is the context key to access the lifecycle context of the inspection.
// This context persists across multiple executions of dryrun and run until the run finishes.
var InspectionContext = typedmap.NewTypedKey[context.Context]("khi.google.com/inspection/context")

// InspectionTaskType is the context key to access the inspection type ID (e.g. googlecloudclustergke).
var InspectionTaskType = typedmap.NewTypedKey[string]("khi.google.com/inspection/type")

// InspectionTaskEnabledFeatures is the context key to access the list of enabled features.
var InspectionTaskEnabledFeatures = typedmap.NewTypedKey[[]string]("khi.google.com/inspection/enabled-features")

// InspectionTypeName is the context key to access the display name of the inspection type.
var InspectionTypeName = typedmap.NewTypedKey[string]("khi.google.com/inspection/type-name")

// InspectionNameRegistryKey is the context key to access the inspection name registry.
var InspectionNameRegistryKey = typedmap.NewTypedKey[InspectionNameRegistry]("khi.google.com/inspection/inspection-name-registry")

// CacheVersionProvidersContextKey is the context key to retrieve runtime cache version providers appended via coreinspection.RunContextOptionArrayElementFromValue.
// DefineCachedTask combines all registered providers into its cache digest so both inspection-scoped and global-scoped caches invalidate cleanly without replacing GlobalSharedMap.
var CacheVersionProvidersContextKey = typedmap.NewTypedKey[*[]CacheVersionProvider]("khi.google.com/inspection/cache-version-providers")

// CacheVersionProvider returns a version token representing a runtime cache generation source such as credentials or environment configuration.
// DefineCachedTask automatically incorporates all registered providers into each cached task's effective input digest.
type CacheVersionProvider func() string
