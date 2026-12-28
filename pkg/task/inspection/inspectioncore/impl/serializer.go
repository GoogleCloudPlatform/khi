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

package inspectioncore_impl

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"

	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	inspectionmetadata "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/metadata"
	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// serializerTask is a subsequent task that must be included in the task graph after log and metric ingester, mapper, and binder tasks.
// It retrieves the Builder instance populated by its preceding tasks and serializes its accumulated contents into the final KHI file.
var serializerTask = inspectiontaskbase.DefineInspectionTask(
	inspectioncore.SerializerTaskID,
	func(b *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[*inspectioncore.FileSystemStore] {
		coretask.After(b, jobModeCommandTaskID.Ref())
		coretask.After(b, inspectioncore.InputInspectionNameTaskID.Ref())
		coretask.After(b, inspectiontaskbase.TagLogIngester.Ref(coretask.FromActiveGraph))
		coretask.After(b, inspectiontaskbase.TagTimelineMapper.Ref(coretask.FromActiveGraph))
		coretask.After(b, inspectiontaskbase.TagMetricIngester.Ref(coretask.FromActiveGraph))
		coretask.After(b, inspectiontaskbase.TagMetricBinder.Ref(coretask.FromActiveGraph))
		return func(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) (*inspectioncore.FileSystemStore, error) {

			if taskMode == inspectioncore.TaskModeDryRun {
				slog.DebugContext(ctx, "Skipping because this is in dryrun mode")
				return nil, nil
			}
			inspectionID := khictx.MustGetValue(ctx, inspectioncore.InspectionTaskInspectionID)
			metadataSet := khictx.MustGetValue(ctx, inspectionmetadata.MapContextKey)
			ioConfig := khictx.MustGetValue(ctx, inspectioncore.CurrentIOConfig)
			builder := khictx.MustGetValue(ctx, inspectioncore.Builder)

			vocabulary, found := typedmap.Get(metadataSet, inspectionmetadata.FilterVocabularyMetadataKey)
			if found {
				vocabulary.Set(inspectionmetadata.FilterVocabulary{
					TimelineTypes: builder.TimelineAccumulator.TimelineTypeVocabulary(inspectionmetadata.TimelineExampleNameLimit),
					LogTypes:      builder.LogAccumulator.LogTypes(),
				})
			}

			// 1. Collect metadata to the v6 builder
			for _, key := range metadataSet.Keys() {
				metadata, found := typedmap.Get(metadataSet, inspectionmetadata.NewMetadataLabelsKey[inspectionmetadata.Metadata](key))
				if !found {
					return nil, fmt.Errorf("expected metadata not found: %s", key)
				}
				if err := builder.MetadataAccumulator.AddMetadata(metadata); err != nil {
					return nil, err
				}
			}

			// 2. Prepare Output File Store for size reporting
			store := inspectioncore.NewFileSystemInspectionResultRepository(filepath.Join(ioConfig.DataDestination, inspectionID+".khi"))

			// 3. Build KHI v6 format and flush remaining chunks
			if err := builder.Build(ctx); err != nil {
				return nil, err
			}

			// 4. Update final file size in metadata
			fileSize, err := store.GetInspectionResultSizeInBytes()
			if err != nil {
				return nil, err
			}

			header, found := typedmap.Get(metadataSet, inspectionmetadata.HeaderMetadataKey)
			if found {
				header.FileSize = fileSize
			}
			return store, nil
		}
	},
	coretask.NewTaskResultRetentionLabel(true),
	coretask.NewRequiredTaskLabel(),
)
