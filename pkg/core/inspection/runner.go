// Copyright 2024 Google LLC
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

package coreinspection

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/GoogleCloudPlatform/khi/pkg/common/filter"
	"github.com/GoogleCloudPlatform/khi/pkg/common/idgenerator"
	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/logger"
	inspectionmetadata "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/metadata"
	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/progress"
	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/summary"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	apiv1 "github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1"
	"github.com/GoogleCloudPlatform/khi/pkg/model/id"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/parameters"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// DefaultFeatureTaskOrder is a number used for sorting feature task when the task has no LabelKeyFeatureTaskOrder label.
var DefaultFeatureTaskOrder = 1000000

// ErrRunTaskGraphNotStarted is returned when an inspection has no observable task graph execution yet.
// Inspections restored from a KHI file also fall into this case because they never execute a task graph.
var ErrRunTaskGraphNotStarted = errors.New("inspection has no observable task graph execution")

var inspectionRunnerGlobalSharedMap = typedmap.NewTypedMap()

// InspectionInterceptor is a function that can intercept the execution of an inspection task.
type InspectionInterceptor func(ctx context.Context, req *inspectioncore.InspectionRequest, next func(context.Context) error) error

// InspectionTaskRunner manages the lifecycle of a single inspection instance.
// It handles task graph resolution, execution, and result retrieval for a given inspection type and feature set.
type InspectionTaskRunner struct {
	inspectionServer *InspectionTaskServer
	// ID uniquely identifies this inspection task runner instance.
	ID                     string
	runIDGenerator         idgenerator.IDGenerator
	enabledFeatures        map[string]bool
	availableTasks         *coretask.TaskSet
	featureTasks           *coretask.TaskSet
	runner                 coretask.TaskRunner
	runTaskGraph           *coretask.TaskSet
	runTaskGraphDAGInfo    *apiv1.TaskDAGInfo
	runnerLock             sync.Mutex
	metadata               *typedmap.ReadonlyTypedMap
	cancel                 context.CancelFunc
	inspectionCtx          context.Context
	inspectionCancel       context.CancelFunc
	inspectionSharedMap    *typedmap.TypedMap
	currentInspectionType  string
	ioconfig               *inspectioncore.IOConfig
	runContextOptions      []RunContextOption
	inspectionCreationTime time.Time
	interceptors           []InspectionInterceptor
	runComplete            chan (struct{})
}

// RunTaskGraphSnapshot is a point-in-time view of the task graph executed by an inspection run.
type RunTaskGraphSnapshot struct {
	// DAG is the API representation of the task graph passed to the task runner when the run started.
	// The topology never changes during a run, so it is built once and shared by every snapshot.
	DAG *apiv1.TaskDAGInfo
	// TaskRunStatuses holds the execution state of each task keyed by the task implementation ID.
	TaskRunStatuses map[string]coretask.TaskRunStatus
	// IsRunFinished reports whether the whole inspection run has already completed.
	IsRunFinished bool
}

// onceWriteCloser wraps an io.WriteCloser so that Close is executed at most once.
type onceWriteCloser struct {
	io.WriteCloser
	once sync.Once
	err  error
}

// NewInspectionRunner creates a new InspectionTaskRunner.
func NewInspectionRunner(server *InspectionTaskServer, ioConfig *inspectioncore.IOConfig, id string, options ...RunContextOption) *InspectionTaskRunner {
	inspectionCtx, inspectionCancel := context.WithCancel(context.Background())
	runner := &InspectionTaskRunner{
		inspectionCreationTime: time.Now(),
		inspectionServer:       server,
		ID:                     id,
		runIDGenerator:         idgenerator.NewPrefixIDGenerator("run-"),
		enabledFeatures:        map[string]bool{},
		availableTasks:         nil,
		featureTasks:           nil,
		runner:                 nil,
		runnerLock:             sync.Mutex{},
		metadata:               nil,
		inspectionSharedMap:    typedmap.NewTypedMap(),
		cancel:                 nil,
		inspectionCtx:          inspectionCtx,
		inspectionCancel:       inspectionCancel,
		currentInspectionType:  "N/A",
		ioconfig:               ioConfig,
		runContextOptions:      options,
		interceptors:           []InspectionInterceptor{},
		runComplete:            make(chan struct{}),
	}
	runner.addDefaultRunContextOptions()
	runner.interceptors = append(runner.interceptors, InspectionTaskLogger(slog.LevelDebug, slog.LevelInfo, parameters.Debug.NoColor == nil || !*parameters.Debug.NoColor))
	return runner
}

// AddInterceptors adds interceptors to the runner.
func (i *InspectionTaskRunner) AddInterceptors(interceptors ...InspectionInterceptor) {
	i.interceptors = append(i.interceptors, interceptors...)
}

// Started returns true if the inspection has been started.
func (i *InspectionTaskRunner) Started() bool {
	return i.runner != nil
}

// InspectionTypeID returns the inspection type ID configured for this runner.
func (i *InspectionTaskRunner) InspectionTypeID() string {
	return i.currentInspectionType
}

// SetInspectionType sets the type of inspection and initializes the available tasks.
// It filters the root task set from the server to get tasks relevant to the specified inspectionType.
func (i *InspectionTaskRunner) SetInspectionType(inspectionType string) error {
	var currentType *InspectionType
	for _, inspection := range i.inspectionServer.inspectionTypes {
		if inspection.Id == inspectionType {
			currentType = inspection
			break
		}
	}
	if currentType == nil {
		return fmt.Errorf("inspection type %s was not found", inspectionType)
	}

	filteredTasks := []coretask.UntypedTask{}
	for _, task := range i.inspectionServer.RootTaskSet.GetAll() {
		if compatible, _ := EvaluateTaskCompatibility(task, currentType); compatible {
			filteredTasks = append(filteredTasks, task)
		}
	}
	filteredTasks = deduplicateTasksByPriority(filteredTasks)

	var err error
	i.availableTasks, err = coretask.NewTaskSet(filteredTasks)
	if err != nil {
		return fmt.Errorf("failed to filter tasks for inspection type %s: %w", currentType.Id, err)
	}

	defaultFeatures := coretask.Subset(i.availableTasks, filter.NewEnabledFilter(inspectioncore.LabelKeyInspectionDefaultFeatureFlag, false))
	defaultFeatureIds := []string{}
	for _, featureTask := range defaultFeatures.GetAll() {
		defaultFeatureIds = append(defaultFeatureIds, featureTask.UntypedID().String())
	}
	i.currentInspectionType = inspectionType
	return i.SetFeatureList(defaultFeatureIds)
}

// FeatureList returns the ordered features and active classification axes for the current inspection type.
func (i *InspectionTaskRunner) FeatureList() (FeatureCatalog, error) {
	if i.availableTasks == nil {
		return FeatureCatalog{}, fmt.Errorf("inspection type is not yet initialized")
	}
	featureSet := coretask.Subset(i.availableTasks, filter.NewEnabledFilter(inspectioncore.LabelKeyInspectionFeatureFlag, false))
	featureTasks := featureSet.GetAll()
	features := make([]FeatureListItem, 0, len(featureTasks))
	rawLabelsByID := make(map[string]map[string]inspectioncore.FeatureLabel, len(featureTasks))
	for _, featureTask := range featureTasks {
		idStr := featureTask.UntypedID().String()
		label := typedmap.GetOrDefault(featureTask.Labels(), inspectioncore.LabelKeyFeatureTaskTitle, fmt.Sprintf("No label Set!(%s)", featureTask.UntypedID()))
		description := typedmap.GetOrDefault(featureTask.Labels(), inspectioncore.LabelKeyFeatureTaskDescription, "")
		order := typedmap.GetOrDefault(featureTask.Labels(), inspectioncore.LabelKeyFeatureTaskOrder, DefaultFeatureTaskOrder)
		defaultEnabled := typedmap.GetOrDefault(featureTask.Labels(), inspectioncore.LabelKeyInspectionDefaultFeatureFlag, false)
		rawLabels := typedmap.GetOrDefault(featureTask.Labels(), inspectioncore.LabelKeyFeatureTaskLabels, nil)
		notes := slices.Clone(typedmap.GetOrDefault(featureTask.Labels(), inspectioncore.LabelKeyFeatureTaskNotes, nil))
		enabled := i.enabledFeatures[idStr]
		if len(rawLabels) > 0 {
			byAxis := make(map[string]inspectioncore.FeatureLabel, len(rawLabels))
			for _, lbl := range rawLabels {
				byAxis[lbl.AxisKey] = lbl
			}
			rawLabelsByID[idStr] = byAxis
		}
		features = append(features, FeatureListItem{
			Id:             idStr,
			Label:          label,
			Description:    description,
			Enabled:        enabled,
			DefaultEnabled: defaultEnabled,
			Notes:          notes,
			Order:          order,
		})
	}
	slices.SortFunc(features, func(a FeatureListItem, b FeatureListItem) int {
		if orderCmp := cmp.Compare(a.Order, b.Order); orderCmp != 0 {
			return orderCmp
		}
		return strings.Compare(a.Id, b.Id)
	})
	activeAxes := resolveFeatureCatalogAxes(features, rawLabelsByID, i.inspectionServer.GetAllFeatureAxes())
	return FeatureCatalog{
		Features: features,
		Axes:     activeAxes,
	}, nil
}

// SetFeatureList sets the list of enabled features for the inspection.
func (i *InspectionTaskRunner) SetFeatureList(featureList []string) error {
	featureTasks := []coretask.UntypedTask{}
	for _, featureId := range featureList {
		featureTask, err := i.availableTasks.Get(featureId)
		if err != nil {
			return err
		}
		if !typedmap.GetOrDefault(featureTask.Labels(), inspectioncore.LabelKeyInspectionFeatureFlag, false) {
			return fmt.Errorf("task `%s` is not marked as a feature but requested to be included in the feature set of an inspection", featureTask.UntypedID())
		}
		featureTasks = append(featureTasks, featureTask)
	}
	featureTaskSet, err := coretask.NewTaskSet(featureTasks)
	if err != nil {
		return err
	}
	i.enabledFeatures = map[string]bool{}
	for _, feature := range featureList {
		i.enabledFeatures[feature] = true
	}
	i.featureTasks = featureTaskSet
	return nil
}

// UpdateFeatureMap updates the enabled features based on the provided map.
// The input map contains feature IDs and a boolean indicating if they should be enabled.
func (i *InspectionTaskRunner) UpdateFeatureMap(featureMap map[string]bool) error {
	for featureId := range featureMap {
		task, err := i.availableTasks.Get(featureId)
		if err != nil {
			return err
		}
		if !typedmap.GetOrDefault(task.Labels(), inspectioncore.LabelKeyInspectionFeatureFlag, false) {
			return fmt.Errorf("task `%s` is not marked as a feature but requested to be included in the feature set of an inspection", task.UntypedID())
		}
		if featureMap[featureId] {
			i.featureTasks.Add(task)
		} else {
			i.featureTasks.Remove(featureId)
		}
		i.enabledFeatures[featureId] = featureMap[featureId]
	}
	return nil
}

// Run executes the inspection. It resolves the task graph, sets up the context
// and metadata, and starts the task runner asynchronously.
func (i *InspectionTaskRunner) Run(ctx context.Context, req *inspectioncore.InspectionRequest) error {
	i.runnerLock.Lock()
	defer i.runnerLock.Unlock()
	if i.runner != nil {
		return fmt.Errorf("this task is already started")
	}
	currentInspectionType := i.inspectionServer.GetInspectionType(i.currentInspectionType)
	runnableTaskGraph, err := i.ResolveTaskGraph()
	if err != nil {
		return err
	}

	runner, err := coretask.NewLocalRunner(runnableTaskGraph)
	if err != nil {
		return err
	}
	runner.AddInterceptor(progress.TaskInterceptor)

	runCtx, runCancel, err := i.withRunContextValues(context.WithoutCancel(ctx), runner, inspectioncore.TaskModeRun, req.Values)
	if err != nil {
		return err
	}

	defaultInspectionName := i.inspectionServer.InspectionNameRegistry().ResolveUniqueName(i.ID, currentInspectionType.Name)
	runMetadata := i.generateMetadataForRun(&inspectionmetadata.HeaderMetadata{
		InspectionName:         defaultInspectionName,
		InspectTimeUnixSeconds: time.Now().Unix(),
		InspectionType:         currentInspectionType.Name,
		InspectionTypeIconPath: currentInspectionType.Icon,
		SuggestedFileName:      "unnamed.khi",
	}, runnableTaskGraph)

	runCtx = khictx.WithValue(runCtx, inspectionmetadata.MapContextKey, runMetadata)

	cancelableCtx, cancel := context.WithCancel(runCtx)
	i.runner = runner
	i.runTaskGraph = runnableTaskGraph
	i.cancel = cancel
	i.metadata = runMetadata

	// Run the inspection with interceptors.
	runFunc := func(ctx context.Context) error {
		if err := i.runner.Run(ctx); err != nil {
			return err
		}
		<-i.runner.Wait()

		progress, _ := typedmap.Get(i.metadata, inspectionmetadata.ProgressMetadataKey)
		if _, err := i.runner.Result(); err != nil {
			if errors.Is(ctx.Err(), context.Canceled) {
				_ = progress.MarkCancelled()
			} else {
				_ = progress.MarkError()
			}
			slog.WarnContext(runCtx, fmt.Sprintf("task %s was finished with an error\n%s", i.ID, err))
			return err
		}

		_ = progress.MarkDone()
		return nil
	}

	for j := len(i.interceptors) - 1; j >= 0; j-- {
		interceptor := i.interceptors[j]
		next := runFunc
		runFunc = func(ctx context.Context) error {
			return interceptor(ctx, req, next)
		}
	}

	go func() {
		defer close(i.runComplete)
		defer i.inspectionCancel()
		defer runCancel()
		defer cancel()
		_ = runFunc(cancelableCtx)
	}()
	return nil
}

// Result returns the final result of a completed inspection.
// It extracts the inspection data store and serializable metadata from the task runner's result.
func (i *InspectionTaskRunner) Result() (*InspectionRunResult, error) {
	if i.runner == nil {
		return nil, fmt.Errorf("this task is not yet started")
	}

	v, err := i.runner.Result()
	if err != nil {
		return nil, err
	}

	inspectionDataStore, found := typedmap.Get(v, typedmap.NewTypedKey[inspectioncore.Store](inspectioncore.SerializerTaskID.ReferenceIDString()))
	if !found {
		return nil, fmt.Errorf("failed to get the serializer result")
	}

	md, err := inspectionmetadata.GetSerializableSubsetMapFromMetadataSet(i.metadata, filter.NewEnabledFilter(inspectionmetadata.LabelKeyIncludedInRunResultFlag, false))
	if err != nil {
		return nil, err
	}
	return &InspectionRunResult{
		Metadata:    md,
		ResultStore: inspectionDataStore,
	}, nil
}

// Metadata returns the serializable metadata of the current run.
func (i *InspectionTaskRunner) Metadata() (map[string]any, error) {
	if i.runner == nil {
		return nil, fmt.Errorf("this task is not yet started")
	}
	md, err := inspectionmetadata.GetSerializableSubsetMapFromMetadataSet(i.metadata, filter.NewEnabledFilter(inspectionmetadata.LabelKeyIncludedInRunResultFlag, false))
	if err != nil {
		return nil, err
	}
	return md, nil
}

// DryRun performs a dry run of the inspection.
// It resolves the task graph and runs it in dry-run mode to collect metadata without executing tasks.
func (i *InspectionTaskRunner) DryRun(ctx context.Context, req *inspectioncore.InspectionRequest) (*InspectionDryRunResult, error) {
	runnableTaskGraph, err := i.ResolveTaskGraph()
	if err != nil {
		slog.ErrorContext(ctx, err.Error())
		return nil, err
	}

	runner, err := coretask.NewLocalRunner(runnableTaskGraph)
	if err != nil {
		return nil, err
	}

	runCtx, runCancel, err := i.withRunContextValues(ctx, runner, inspectioncore.TaskModeDryRun, req.Values)
	if err != nil {
		return nil, err
	}
	defer runCancel()

	dryrunMetadata := i.generateMetadataForDryRun(&inspectionmetadata.HeaderMetadata{}, runnableTaskGraph)

	runCtx = khictx.WithValue(runCtx, inspectionmetadata.MapContextKey, dryrunMetadata)

	runFunc := func(ctx context.Context) error {
		err := runner.Run(ctx)
		if err != nil {
			return err
		}
		<-runner.Wait()
		_, err = runner.Result()
		return err
	}

	for j := len(i.interceptors) - 1; j >= 0; j-- {
		interceptor := i.interceptors[j]
		next := runFunc
		runFunc = func(ctx context.Context) error {
			return interceptor(ctx, req, next)
		}
	}
	err = runFunc(runCtx)
	if err != nil {
		slog.ErrorContext(runCtx, err.Error())
		return nil, err
	}
	md, err := inspectionmetadata.GetSerializableSubsetMapFromMetadataSet(dryrunMetadata, filter.NewEnabledFilter(inspectionmetadata.LabelKeyIncludedInDryRunResultFlag, false))
	if err != nil {
		return nil, err
	}
	return &InspectionDryRunResult{
		Metadata: md,
	}, nil
}

// GetCurrentMetadata returns the metadata map for the current inspection run.
func (i *InspectionTaskRunner) GetCurrentMetadata() (*typedmap.ReadonlyTypedMap, error) {
	if i.metadata == nil {
		return nil, fmt.Errorf("this task hasn't been started")
	}
	return i.metadata, nil
}

// Cancel requests the cancellation of a running inspection.
func (i *InspectionTaskRunner) Cancel() error {
	i.runnerLock.Lock()
	defer i.runnerLock.Unlock()
	if i.runner == nil {
		return fmt.Errorf("this task is not yet started")
	}
	select {
	case <-i.runner.Wait():
		return fmt.Errorf("task %s is already finished", i.ID)
	default:
	}
	i.cancel()
	return nil
}

// Wait returns a channel that is closed when the inspection finishes.
func (i *InspectionTaskRunner) Wait() <-chan struct{} {
	return i.runComplete
}

// ResolveTaskGraph resolves the task graph for the current inspection runner and returns the runnable TaskSet.
func (i *InspectionTaskRunner) ResolveTaskGraph() (*coretask.TaskSet, error) {
	if i.featureTasks == nil || i.availableTasks == nil {
		return nil, fmt.Errorf("this runner is not ready for resolving graph")
	}
	featureSet := coretask.Subset(i.availableTasks, filter.NewEnabledFilter(inspectioncore.LabelKeyInspectionFeatureFlag, false))
	var disabledTasks []coretask.UntypedTask
	for _, t := range featureSet.GetAll() {
		if !i.enabledFeatures[t.UntypedID().String()] {
			disabledTasks = append(disabledTasks, t)
		}
	}
	return coretask.ResolveGraph(i.featureTasks.GetAll(), i.availableTasks.GetAll(), disabledTasks)
}

// TakeRunTaskGraphSnapshot returns the task graph being executed along with the latest run status of
// each task. It returns ErrRunTaskGraphNotStarted when the inspection has no task graph execution to observe.
func (i *InspectionTaskRunner) TakeRunTaskGraphSnapshot() (*RunTaskGraphSnapshot, error) {
	runner, dag, err := i.runTaskGraphView()
	if err != nil {
		return nil, err
	}

	isRunFinished := false
	select {
	case <-i.runComplete:
		isRunFinished = true
	default:
	}

	return &RunTaskGraphSnapshot{
		DAG:             dag,
		TaskRunStatuses: runner.TaskRunStatuses(),
		IsRunFinished:   isRunFinished,
	}, nil
}

func (i *InspectionTaskRunner) addDefaultRunContextOptions() {
	// Options common for any run from this runner.
	defaultRunContextOptions := []RunContextOption{
		RunContextOptionFromFunc(inspectioncore.InspectionTaskType, func(ctx context.Context, mode inspectioncore.InspectionTaskModeType) (string, error) {
			return i.currentInspectionType, nil
		}),
		RunContextOptionFromFunc(inspectioncore.InspectionTypeName, func(ctx context.Context, mode inspectioncore.InspectionTaskModeType) (string, error) {
			if inspectionType := i.inspectionServer.GetInspectionType(i.currentInspectionType); inspectionType != nil && inspectionType.Name != "" {
				return inspectionType.Name, nil
			}
			return "Inspection", nil
		}),
		RunContextOptionFromFunc(inspectioncore.InspectionNameRegistryKey, func(ctx context.Context, mode inspectioncore.InspectionTaskModeType) (inspectioncore.InspectionNameRegistry, error) {
			return i.inspectionServer.InspectionNameRegistry(), nil
		}),
		RunContextOptionFromFunc(inspectioncore.InspectionTaskEnabledFeatures, func(ctx context.Context, mode inspectioncore.InspectionTaskModeType) ([]string, error) {
			var enabledFeatures []string
			for f, enabled := range i.enabledFeatures {
				if enabled {
					enabledFeatures = append(enabledFeatures, f)
				}
			}
			return enabledFeatures, nil
		}),
		RunContextOptionFromValue(inspectioncore.InspectionCreationTime, i.inspectionCreationTime),

		RunContextOptionFromValue(inspectioncore.InspectionContext, i.inspectionCtx),
		RunContextOptionFromFunc(inspectioncore.InspectionTaskRunID, func(ctx context.Context, mode inspectioncore.InspectionTaskModeType) (string, error) {
			return i.runIDGenerator.Generate(), nil
		}),
		RunContextOptionFromValue(inspectioncore.InspectionTaskInspectionID, i.ID),
		RunContextOptionFromValue(inspectioncore.InspectionSharedMap, i.inspectionSharedMap),
		RunContextOptionFromValue(inspectioncore.GlobalSharedMap, inspectionRunnerGlobalSharedMap),
		RunContextOptionFromValue(inspectioncore.CurrentIOConfig, i.ioconfig),
		RunContextOptionFromFunc(inspectioncore.IDGenerator, func(ctx context.Context, mode inspectioncore.InspectionTaskModeType) (*id.Generator, error) {
			return id.NewGenerator(), nil
		}),
		RunContextOptionFromFunc(inspectioncore.Builder, func(ctx context.Context, mode inspectioncore.InspectionTaskModeType) (*khifilev6.Builder, error) {
			var writer *khifilev6.Writer
			var closer io.Closer
			if mode == inspectioncore.TaskModeDryRun {
				var err error
				writer, err = khifilev6.NewWriter(io.Discard)
				if err != nil {
					return nil, err
				}
			} else {
				store := inspectioncore.NewFileSystemInspectionResultRepository(filepath.Join(i.ioconfig.DataDestination, i.ID+".khi"))
				fileWriter, err := store.GetWriter()
				if err != nil {
					return nil, err
				}
				onceCloser := &onceWriteCloser{WriteCloser: fileWriter}
				writer, err = khifilev6.NewWriter(onceCloser)
				if err != nil {
					_ = onceCloser.Close()
					return nil, err
				}
				closer = onceCloser
			}
			builder := khifilev6.NewBuilder(khictx.MustGetValue(ctx, inspectioncore.IDGenerator), writer)
			context.AfterFunc(ctx, func() {
				builder.Dispose()
				if closer != nil {
					_ = closer.Close()
				}
			})
			return builder, nil
		}),
	}

	i.runContextOptions = append(i.runContextOptions, defaultRunContextOptions...)
}

// withRunContextValues returns a cancelable context populated with the values specific to a single task run and its cancel function.
func (i *InspectionTaskRunner) withRunContextValues(ctx context.Context, runner coretask.TaskRunner, runMode inspectioncore.InspectionTaskModeType, taskInput map[string]any) (context.Context, context.CancelFunc, error) {
	ctx, cancel := context.WithCancel(ctx)
	opts := make([]RunContextOption, 0, len(i.runContextOptions)+3)
	opts = append(opts, i.runContextOptions...)
	// Add option values determined for this run call.
	opts = append(opts, RunContextOptionFromValue(inspectioncore.TaskRunner, runner))
	opts = append(opts, RunContextOptionFromValue(inspectioncore.InspectionTaskInput, taskInput))
	opts = append(opts, RunContextOptionFromValue(inspectioncore.InspectionTaskMode, runMode))

	var err error
	for _, opt := range opts {
		if ctx, err = opt(ctx, runMode); err != nil {
			cancel()
			return nil, nil, err
		}
	}
	return ctx, cancel, nil
}

// runTaskGraphView returns the runner and the memoized DAG of the current run under runnerLock.
func (i *InspectionTaskRunner) runTaskGraphView() (coretask.TaskRunner, *apiv1.TaskDAGInfo, error) {
	i.runnerLock.Lock()
	defer i.runnerLock.Unlock()
	if i.runTaskGraph == nil {
		return nil, nil, fmt.Errorf("inspection %s: %w", i.ID, ErrRunTaskGraphNotStarted)
	}
	if i.runTaskGraphDAGInfo == nil {
		i.runTaskGraphDAGInfo = buildTaskDAGInfoFromTaskSet(i.runTaskGraph)
	}
	return i.runner, i.runTaskGraphDAGInfo, nil
}

func (i *InspectionTaskRunner) generateMetadataForDryRun(initHeader *inspectionmetadata.HeaderMetadata, taskGraph *coretask.TaskSet) *typedmap.ReadonlyTypedMap {
	writableMetadata := typedmap.NewTypedMap()
	i.addCommonMetadata(writableMetadata, initHeader, taskGraph)
	return writableMetadata.AsReadonly()
}

func (i *InspectionTaskRunner) generateMetadataForRun(initHeader *inspectionmetadata.HeaderMetadata, taskGraph *coretask.TaskSet) *typedmap.ReadonlyTypedMap {
	writableMetadata := typedmap.NewTypedMap()
	i.addCommonMetadata(writableMetadata, initHeader, taskGraph)
	return writableMetadata.AsReadonly()
}

func (i *InspectionTaskRunner) addCommonMetadata(writableMetadata *typedmap.TypedMap, initHeader *inspectionmetadata.HeaderMetadata, taskGraph *coretask.TaskSet) {
	typedmap.Set(writableMetadata, inspectionmetadata.HeaderMetadataKey, initHeader)
	typedmap.Set(writableMetadata, inspectionmetadata.ErrorMessageSetMetadataKey, inspectionmetadata.NewErrorMessageSetMetadata())
	typedmap.Set(writableMetadata, inspectionmetadata.FormFieldSetMetadataKey, inspectionmetadata.NewFormFieldSetMetadata())
	typedmap.Set(writableMetadata, inspectionmetadata.QueryMetadataKey, inspectionmetadata.NewQueryMetadata())
	typedmap.Set(writableMetadata, inspectionmetadata.FilterVocabularyMetadataKey, inspectionmetadata.NewFilterVocabularyMetadata())
	typedmap.Set(writableMetadata, inspectionmetadata.LogMetadataKey, inspectionmetadata.NewLogMetadata())
	typedmap.Set(writableMetadata, inspectionmetadata.JobModeCommandMetadataKey, inspectionmetadata.NewJobModeCommandMetadata(""))

	progressMeta := inspectionmetadata.NewProgress()
	progressMeta.SetTotalTaskCount(len(taskGraph.GetAll()))
	typedmap.Set(writableMetadata, inspectionmetadata.ProgressMetadataKey, progressMeta)

	typedmap.Set(writableMetadata, summary.MetadataKey, summary.NewCollector(taskGraph))
}

// InspectionTaskLogger returns an InspectionInterceptor that registers per-task slog handlers for the inspection run.
func InspectionTaskLogger(logLevelForRun slog.Level, logLevelForDryRun slog.Level, withColor bool) InspectionInterceptor {
	return func(ctx context.Context, req *inspectioncore.InspectionRequest, next func(context.Context) error) error {
		logMetadata := inspectionmetadata.NewLogMetadata()
		inspectionID := khictx.MustGetValue(ctx, inspectioncore.InspectionTaskInspectionID)
		runID := khictx.MustGetValue(ctx, inspectioncore.InspectionTaskRunID)
		mode := khictx.MustGetValue(ctx, inspectioncore.InspectionTaskMode)
		runner := khictx.MustGetValue(ctx, inspectioncore.TaskRunner)
		logLevel := logLevelForRun
		if mode == inspectioncore.TaskModeDryRun {
			logLevel = logLevelForDryRun
		}

		for _, def := range runner.Tasks() {
			l := makeLogger(logLevel, logMetadata.GetTaskLogBuffer(def.UntypedID()), withColor)
			logger.RegisterTaskLogger(inspectionID, def.UntypedID(), runID, l)
		}
		err := next(ctx)
		if err != nil {
			return err
		}
		for _, task := range runner.Tasks() {
			logger.UnregisterTaskLogger(inspectionID, task.UntypedID(), runID)
		}
		return nil
	}
}

func (c *onceWriteCloser) Close() error {
	c.once.Do(func() {
		c.err = c.WriteCloser.Close()
	})
	return c.err
}

// deduplicateTasksByPriority retains only the task with the highest LabelKeyTaskSelectionPriority for each TaskRef, sorted by reference name.
func deduplicateTasksByPriority(tasks []coretask.UntypedTask) []coretask.UntypedTask {
	bestTaskForRef := map[string]coretask.UntypedTask{}
	for _, task := range tasks {
		refID := task.UntypedID().ReferenceIDString()
		existing, found := bestTaskForRef[refID]
		if !found {
			bestTaskForRef[refID] = task
			continue
		}

		priorityExisting := typedmap.GetOrDefault(existing.Labels(), coretask.LabelKeyTaskSelectionPriority, 0)
		priorityNew := typedmap.GetOrDefault(task.Labels(), coretask.LabelKeyTaskSelectionPriority, 0)
		if priorityNew > priorityExisting {
			bestTaskForRef[refID] = task
		} else if priorityNew == priorityExisting {
			if strings.Compare(task.UntypedID().String(), existing.UntypedID().String()) > 0 {
				slog.Warn("Multiple tasks for same RefID. Choosing the lexicographically larger task ID.", "refID", refID, "taskID1", task.UntypedID().String(), "taskID2", existing.UntypedID().String())
				bestTaskForRef[refID] = task
			}
		}
	}

	deduplicated := make([]coretask.UntypedTask, 0, len(bestTaskForRef))
	for _, task := range bestTaskForRef {
		deduplicated = append(deduplicated, task)
	}
	slices.SortFunc(deduplicated, func(a, b coretask.UntypedTask) int {
		return strings.Compare(a.UntypedID().ReferenceIDString(), b.UntypedID().ReferenceIDString())
	})
	return deduplicated
}

// resolveFeatureCatalogAxes fills axis defaults, filters to active axes, trims unused axis values, and appends resolved labels onto features in axis order.
func resolveFeatureCatalogAxes(
	features []FeatureListItem,
	rawLabelsByID map[string]map[string]inspectioncore.FeatureLabel,
	registeredAxes []inspectioncore.FeatureAxis,
) []inspectioncore.FeatureAxis {
	activeAxes := make([]inspectioncore.FeatureAxis, 0, len(registeredAxes))
	for _, axis := range registeredAxes {
		if trimmedAxis, active := resolveSingleFeatureAxis(features, rawLabelsByID, axis); active {
			activeAxes = append(activeAxes, trimmedAxis)
		}
	}
	return activeAxes
}

// resolveSingleFeatureAxis resolves one axis across features, returning the value-trimmed axis and appending labels when the axis is active.
func resolveSingleFeatureAxis(
	features []FeatureListItem,
	rawLabelsByID map[string]map[string]inspectioncore.FeatureLabel,
	axis inspectioncore.FeatureAxis,
) (inspectioncore.FeatureAxis, bool) {
	type resolvedLabel struct {
		label inspectioncore.FeatureLabel
		found bool
	}
	resolved := make([]resolvedLabel, len(features))
	distinctValues := make(map[string]struct{})
	hasVisibleChip := false
	for idx, feature := range features {
		lbl, found := resolveFeatureAxisLabel(rawLabelsByID[feature.Id], axis)
		if !found {
			continue
		}
		resolved[idx] = resolvedLabel{
			label: lbl,
			found: true,
		}
		distinctValues[lbl.Value] = struct{}{}
		if !lbl.Defaulted || axis.ShowChipForDefault {
			hasVisibleChip = true
		}
	}
	// Only axis.DefaultValue is synthesized with Defaulted=true, so any axis with multiple values has a visible chip.
	if !hasVisibleChip {
		return inspectioncore.FeatureAxis{}, false
	}
	axis.Values = filterAxisValues(axis.Values, distinctValues)
	for idx, entry := range resolved {
		if entry.found {
			features[idx].Labels = append(features[idx].Labels, entry.label)
		}
	}
	return axis, true
}

// resolveFeatureAxisLabel returns the explicit label for axis on a feature, or synthesizes a defaulted label when axis.DefaultValue is non-empty.
func resolveFeatureAxisLabel(
	rawLabels map[string]inspectioncore.FeatureLabel,
	axis inspectioncore.FeatureAxis,
) (inspectioncore.FeatureLabel, bool) {
	if lbl, found := rawLabels[axis.Key]; found {
		return lbl, true
	}
	if axis.DefaultValue == "" {
		return inspectioncore.FeatureLabel{}, false
	}
	return inspectioncore.FeatureLabel{
		AxisKey:   axis.Key,
		Value:     axis.DefaultValue,
		Defaulted: true,
	}, true
}

// filterAxisValues retains only axis values present in presentValues while preserving their existing order.
func filterAxisValues(
	values []inspectioncore.FeatureAxisValue,
	presentValues map[string]struct{},
) []inspectioncore.FeatureAxisValue {
	trimmed := make([]inspectioncore.FeatureAxisValue, 0, len(values))
	for _, val := range values {
		if _, present := presentValues[val.Value]; present {
			trimmed = append(trimmed, val)
		}
	}
	return trimmed
}

func makeLogger(minLevel slog.Level, logBuffer *bytes.Buffer, withColor bool) slog.Handler {
	logThrottleCount := 10 // Similar logs over logThrottleCount will be discarded

	return logger.NewTeeHandler(
		logger.NewThrottleFilter(logThrottleCount, logger.NewSeverityFilter(minLevel, logger.NewKHIFormatLogger(os.Stdout, withColor))),
		logger.NewThrottleFilter(logThrottleCount, logger.NewSeverityFilter(minLevel, logger.NewKHIFormatLogger(logBuffer, false))),
	)
}
