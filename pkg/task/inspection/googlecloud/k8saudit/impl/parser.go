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

package k8saudit_impl

import (
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	commonk8saudit "github.com/GoogleCloudPlatform/khi/pkg/task/inspection/common/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8saudit"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// gcpK8sAuditLogExtractorTask provides K8sAuditLogExtractor for GCP audit logs.
var gcpK8sAuditLogExtractorTask = coretask.DefineConstant(
	k8saudit.GCPK8sAuditLogExtractorTaskID,
	k8saudit.ExtractGCPK8sAuditLog,
)

// gcpK8sAuditLogErrorExtractorTask provides K8sAuditLogErrorExtractor for GCP audit logs.
var gcpK8sAuditLogErrorExtractorTask = coretask.DefineConstant(
	k8saudit.GCPK8sAuditLogErrorExtractorTaskID,
	k8saudit.ExtractGCPK8sAuditLogError,
)

// gcpK8sAuditLogParserTailTask waits for all Kubernetes audit log mappers so that selecting the Kubernetes Audit Logs feature runs them.
var gcpK8sAuditLogParserTailTask = coretask.DefineTailTask(
	k8saudit.GCPK8sAuditLogParserTailTaskID,
	[]coretask.Dependency{
		commonk8saudit.NonSuccessLogLogToTimelineMapperTaskID.Ref(),
		commonk8saudit.NamespaceRequestLogToTimelineMapperTaskID.Ref(),
		commonk8saudit.ResourceRevisionLogToTimelineMapperTaskID.Ref(),
		commonk8saudit.ConditionLogToTimelineMapperTaskID.Ref(),
		commonk8saudit.ResourceOwnerReferenceTimelineMapperTaskID.Ref(),
		commonk8saudit.PodPhaseLogToTimelineMapperTaskID.Ref(),
		commonk8saudit.EndpointResourceLogToTimelineMapperTaskID.Ref(),
		commonk8saudit.ContainerLogToTimelineMapperTaskID.Ref(),
	},
	inspectioncore.FeatureTaskLabel(inspectioncore.FeatureTaskSpec{
		Title:          "Kubernetes Audit Logs",
		Description:    "API requests, errors, and resource changes (such as create, update, and delete) for each cluster resource.",
		Order:          1001,
		DefaultEnabled: true,
		Labels: []inspectioncore.FeatureLabel{
			inspectioncore.DomainCoreKubernetes,
			gcpcommon.SourceCloudLogging,
			inspectioncore.CostMedium.WithTooltip(`Volume grows with cluster API activity. Filter by "Kind" and "Namespaces" in Step 3.`),
		},
	}),
)
