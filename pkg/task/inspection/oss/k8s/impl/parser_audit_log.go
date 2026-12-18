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

package ossk8s_impl

import (
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
	ossk8s "github.com/GoogleCloudPlatform/khi/pkg/task/inspection/oss/k8s"
)

// ossK8sAuditLogExtractorTask provides K8sAuditLogExtractor for OSS audit logs.
var ossK8sAuditLogExtractorTask = coretask.DefineConstant(
	ossk8s.OSSK8sAuditLogExtractorTaskID,
	ossk8s.ExtractOSSK8sAuditLog,
)

// ossK8sAuditLogErrorExtractorTask provides K8sAuditLogErrorExtractor for OSS audit logs.
var ossK8sAuditLogErrorExtractorTask = coretask.DefineConstant(
	ossk8s.OSSK8sAuditLogErrorExtractorTaskID,
	ossk8s.ExtractOSSK8sAuditLogError,
)

// ossK8sAuditLogParserTailTask waits for all Kubernetes audit log mappers so that selecting the Kubernetes Audit Logs feature runs them.
var ossK8sAuditLogParserTailTask = coretask.DefineTailTask(
	ossk8s.OSSK8sAuditLogParserTailTaskID,
	[]coretask.Dependency{
		k8saudit.NonSuccessLogLogToTimelineMapperTaskID.Ref(),
		k8saudit.NamespaceRequestLogToTimelineMapperTaskID.Ref(),
		k8saudit.ResourceRevisionLogToTimelineMapperTaskID.Ref(),
		k8saudit.ConditionLogToTimelineMapperTaskID.Ref(),
		k8saudit.ResourceOwnerReferenceTimelineMapperTaskID.Ref(),
		k8saudit.PodPhaseLogToTimelineMapperTaskID.Ref(),
		k8saudit.EndpointResourceLogToTimelineMapperTaskID.Ref(),
		k8saudit.ContainerLogToTimelineMapperTaskID.Ref(),
	},
	inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{
		Title:          "Kubernetes Audit Logs",
		Description:    "API requests, errors, and resource changes parsed from uploaded JSONL audit log files.",
		Order:          1001,
		DefaultEnabled: true,
		Labels: []inspectioncore.FeatureLabel{
			inspectioncore.DomainCoreKubernetes,
			sourceLogFile,
			costLogFile,
		},
	}),
)
