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

package csm_impl

import (
	"context"
	"strings"

	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/progress"
	inspectiontaskbase "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/taskbase"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/csm"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// csmClusterIdentifierTask extracts the unique cluster identifier(s) from BackendService names.
// CSM BackendService names follow the pattern: gsmrsvd-(cluster-identifier)-(neg-id).
var csmClusterIdentifierTask = inspectiontaskbase.DefineInspectionTask(
	csm.CSMClusterIdentifierTaskID,
	func(b *coretask.Binder) inspectiontaskbase.InspectionTaskFunc[[]string] {
		negToBackendService := coretask.Use(b, k8scommon.NEGToBackendServiceInventoryTaskID.Ref())
		return func(ctx context.Context, taskMode inspectioncore.InspectionTaskModeType) ([]string, error) {
			if taskMode == inspectioncore.TaskModeDryRun {
				return nil, nil
			}

			inventory := negToBackendService.Get(ctx)
			tracker := progress.NewTracker(ctx, len(inventory))
			defer tracker.Done()

			uniqueIds := make(map[string]struct{})

			for _, bsNames := range inventory {
				for _, bsName := range bsNames {
					if !strings.HasPrefix(bsName, "gsmrsvd-") {
						continue
					}
					// gsmrsvd-<cluster-id>-<neg-id>
					if parts := strings.Split(bsName, "-"); len(parts) >= 3 {
						uniqueIds[parts[1]] = struct{}{}
					}
				}
				tracker.Inc()
			}

			result := make([]string, 0, len(uniqueIds))
			for id := range uniqueIds {
				result = append(result, id)
			}
			return result, nil
		}
	},
)
