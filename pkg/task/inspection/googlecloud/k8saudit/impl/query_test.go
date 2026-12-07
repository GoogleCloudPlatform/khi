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

package k8saudit_impl

import (
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud"
	"github.com/GoogleCloudPlatform/khi/pkg/common/khictx"
	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/gcpqueryutil"
	inspectionmetadata "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/metadata"
	inspectiontest "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/test"
	tasktest "github.com/GoogleCloudPlatform/khi/pkg/core/task/test"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
	gcp_test "github.com/GoogleCloudPlatform/khi/pkg/testutil/gcp"
)

func TestGenerateK8sAuditStructuredQuery(t *testing.T) {
	cluster := k8scommon.GoogleCloudClusterIdentity{
		ClusterName: "foo-cluster",
		ProjectID:   "foo-project",
		Location:    "foo-location",
	}

	testCases := []struct {
		name                   string
		cluster                k8scommon.GoogleCloudClusterIdentity
		kindFilter             *gcpqueryutil.SetFilterParseResult
		namespaceFilter        *gcpqueryutil.SetFilterParseResult
		wantQuery              string
		wantMetricFilters      []string
		wantSupportMetricsFlag bool
	}{
		{
			name:    "kind additive and namespaced scope",
			cluster: cluster,
			kindFilter: &gcpqueryutil.SetFilterParseResult{
				Additives: []string{"pods", "deployments", "jobs"},
			},
			namespaceFilter: &gcpqueryutil.SetFilterParseResult{
				Additives: []string{"#namespaced"},
			},
			wantQuery: `resource.type="k8s_cluster"
resource.labels.project_id="foo-project"
resource.labels.location="foo-location"
resource.labels.cluster_name="foo-cluster"
(LOG_ID("cloudaudit.googleapis.com/activity") OR LOG_ID("cloudaudit.googleapis.com/data_access"))
protoPayload.serviceName="k8s.io"
protoPayload.methodName=~"\.(create|update|patch|delete|deletecollection|pods\.(exec|attach|portforward)\.get)$"
protoPayload.methodName=~"\.(pods|deployments|jobs)\."
protoPayload.resourceName:"namespaces/"`,
			wantMetricFilters: []string{
				`metric.type = "logging.googleapis.com/log_entry_count" AND resource.type = "k8s_cluster" AND resource.labels.project_id = "foo-project" AND resource.labels.location = "foo-location" AND resource.labels.cluster_name = "foo-cluster" AND metric.labels.log = one_of("cloudaudit.googleapis.com/activity", "cloudaudit.googleapis.com/data_access")`,
			},
			wantSupportMetricsFlag: false,
		},
		{
			name:    "kind subtractive and both scopes",
			cluster: cluster,
			kindFilter: &gcpqueryutil.SetFilterParseResult{
				SubtractMode: true,
				Subtractives: []string{"pods", "deployments"},
			},
			namespaceFilter: &gcpqueryutil.SetFilterParseResult{
				Additives: []string{"#cluster-scoped", "#namespaced"},
			},
			wantQuery: `resource.type="k8s_cluster"
resource.labels.project_id="foo-project"
resource.labels.location="foo-location"
resource.labels.cluster_name="foo-cluster"
(LOG_ID("cloudaudit.googleapis.com/activity") OR LOG_ID("cloudaudit.googleapis.com/data_access"))
protoPayload.serviceName="k8s.io"
protoPayload.methodName=~"\.(create|update|patch|delete|deletecollection|pods\.(exec|attach|portforward)\.get)$"
-protoPayload.methodName=~"\.(pods|deployments)\."`,
			wantMetricFilters: []string{
				`metric.type = "logging.googleapis.com/log_entry_count" AND resource.type = "k8s_cluster" AND resource.labels.project_id = "foo-project" AND resource.labels.location = "foo-location" AND resource.labels.cluster_name = "foo-cluster" AND metric.labels.log = one_of("cloudaudit.googleapis.com/activity", "cloudaudit.googleapis.com/data_access")`,
			},
			wantSupportMetricsFlag: false,
		},
		{
			name:    "empty kind filter and cluster-scoped with specific namespace",
			cluster: cluster,
			kindFilter: &gcpqueryutil.SetFilterParseResult{
				SubtractMode: true,
				Subtractives: []string{},
			},
			namespaceFilter: &gcpqueryutil.SetFilterParseResult{
				Additives: []string{"#cluster-scoped", "kube-system", "default"},
			},
			wantQuery: `resource.type="k8s_cluster"
resource.labels.project_id="foo-project"
resource.labels.location="foo-location"
resource.labels.cluster_name="foo-cluster"
(LOG_ID("cloudaudit.googleapis.com/activity") OR LOG_ID("cloudaudit.googleapis.com/data_access"))
protoPayload.serviceName="k8s.io"
protoPayload.methodName=~"\.(create|update|patch|delete|deletecollection|pods\.(exec|attach|portforward)\.get)$"
(protoPayload.resourceName:("/namespaces/kube-system" OR "/namespaces/default") OR NOT (protoPayload.resourceName:"/namespaces/"))`,
			wantMetricFilters: []string{
				`metric.type = "logging.googleapis.com/log_entry_count" AND resource.type = "k8s_cluster" AND resource.labels.project_id = "foo-project" AND resource.labels.location = "foo-location" AND resource.labels.cluster_name = "foo-cluster" AND metric.labels.log = one_of("cloudaudit.googleapis.com/activity", "cloudaudit.googleapis.com/data_access")`,
			},
			wantSupportMetricsFlag: false,
		},
		{
			name:    "cluster-scoped only",
			cluster: cluster,
			kindFilter: &gcpqueryutil.SetFilterParseResult{
				SubtractMode: true,
				Subtractives: []string{},
			},
			namespaceFilter: &gcpqueryutil.SetFilterParseResult{
				Additives: []string{"#cluster-scoped"},
			},
			wantQuery: `resource.type="k8s_cluster"
resource.labels.project_id="foo-project"
resource.labels.location="foo-location"
resource.labels.cluster_name="foo-cluster"
(LOG_ID("cloudaudit.googleapis.com/activity") OR LOG_ID("cloudaudit.googleapis.com/data_access"))
protoPayload.serviceName="k8s.io"
protoPayload.methodName=~"\.(create|update|patch|delete|deletecollection|pods\.(exec|attach|portforward)\.get)$"
-protoPayload.resourceName:"/namespaces/"`,
			wantMetricFilters: []string{
				`metric.type = "logging.googleapis.com/log_entry_count" AND resource.type = "k8s_cluster" AND resource.labels.project_id = "foo-project" AND resource.labels.location = "foo-location" AND resource.labels.cluster_name = "foo-cluster" AND metric.labels.log = one_of("cloudaudit.googleapis.com/activity", "cloudaudit.googleapis.com/data_access")`,
			},
			wantSupportMetricsFlag: false,
		},
		{
			name:    "specific namespaces only",
			cluster: cluster,
			kindFilter: &gcpqueryutil.SetFilterParseResult{
				SubtractMode: true,
				Subtractives: []string{},
			},
			namespaceFilter: &gcpqueryutil.SetFilterParseResult{
				Additives: []string{"kube-system", "default"},
			},
			wantQuery: `resource.type="k8s_cluster"
resource.labels.project_id="foo-project"
resource.labels.location="foo-location"
resource.labels.cluster_name="foo-cluster"
(LOG_ID("cloudaudit.googleapis.com/activity") OR LOG_ID("cloudaudit.googleapis.com/data_access"))
protoPayload.serviceName="k8s.io"
protoPayload.methodName=~"\.(create|update|patch|delete|deletecollection|pods\.(exec|attach|portforward)\.get)$"
protoPayload.resourceName:("/namespaces/kube-system" OR "/namespaces/default")`,
			wantMetricFilters: []string{
				`metric.type = "logging.googleapis.com/log_entry_count" AND resource.type = "k8s_cluster" AND resource.labels.project_id = "foo-project" AND resource.labels.location = "foo-location" AND resource.labels.cluster_name = "foo-cluster" AND metric.labels.log = one_of("cloudaudit.googleapis.com/activity", "cloudaudit.googleapis.com/data_access")`,
			},
			wantSupportMetricsFlag: false,
		},
		{
			name:    "subtractive namespace mode (unsupported)",
			cluster: cluster,
			kindFilter: &gcpqueryutil.SetFilterParseResult{
				SubtractMode: true,
				Subtractives: []string{},
			},
			namespaceFilter: &gcpqueryutil.SetFilterParseResult{
				SubtractMode: true,
			},
			wantQuery: `resource.type="k8s_cluster"
resource.labels.project_id="foo-project"
resource.labels.location="foo-location"
resource.labels.cluster_name="foo-cluster"
(LOG_ID("cloudaudit.googleapis.com/activity") OR LOG_ID("cloudaudit.googleapis.com/data_access"))
protoPayload.serviceName="k8s.io"
protoPayload.methodName=~"\.(create|update|patch|delete|deletecollection|pods\.(exec|attach|portforward)\.get)$"
-- Unsupported operation`,
			wantMetricFilters: []string{
				`metric.type = "logging.googleapis.com/log_entry_count" AND resource.type = "k8s_cluster" AND resource.labels.project_id = "foo-project" AND resource.labels.location = "foo-location" AND resource.labels.cluster_name = "foo-cluster" AND metric.labels.log = one_of("cloudaudit.googleapis.com/activity", "cloudaudit.googleapis.com/data_access")`,
			},
			wantSupportMetricsFlag: false,
		},
		{
			name:    "validation error on kind and namespace",
			cluster: cluster,
			kindFilter: &gcpqueryutil.SetFilterParseResult{
				ValidationError: "kind error",
			},
			namespaceFilter: &gcpqueryutil.SetFilterParseResult{
				ValidationError: "namespace error",
			},
			wantQuery: `resource.type="k8s_cluster"
resource.labels.project_id="foo-project"
resource.labels.location="foo-location"
resource.labels.cluster_name="foo-cluster"
(LOG_ID("cloudaudit.googleapis.com/activity") OR LOG_ID("cloudaudit.googleapis.com/data_access"))
protoPayload.serviceName="k8s.io"
protoPayload.methodName=~"\.(create|update|patch|delete|deletecollection|pods\.(exec|attach|portforward)\.get)$"
-- Failed to generate kind filter due to the validation error "kind error"
-- Failed to generate namespace filter due to the validation error "namespace error"`,
			wantMetricFilters: []string{
				`metric.type = "logging.googleapis.com/log_entry_count" AND resource.type = "k8s_cluster" AND resource.labels.project_id = "foo-project" AND resource.labels.location = "foo-location" AND resource.labels.cluster_name = "foo-cluster" AND metric.labels.log = one_of("cloudaudit.googleapis.com/activity", "cloudaudit.googleapis.com/data_access")`,
			},
			wantSupportMetricsFlag: false,
		},
		{
			name:    "empty additives for kind and namespace",
			cluster: cluster,
			kindFilter: &gcpqueryutil.SetFilterParseResult{
				Additives: []string{},
			},
			namespaceFilter: &gcpqueryutil.SetFilterParseResult{
				Additives: []string{},
			},
			wantQuery: `resource.type="k8s_cluster"
resource.labels.project_id="foo-project"
resource.labels.location="foo-location"
resource.labels.cluster_name="foo-cluster"
(LOG_ID("cloudaudit.googleapis.com/activity") OR LOG_ID("cloudaudit.googleapis.com/data_access"))
protoPayload.serviceName="k8s.io"
protoPayload.methodName=~"\.(create|update|patch|delete|deletecollection|pods\.(exec|attach|portforward)\.get)$"
-- Invalid: none of the resources will be selected. Ignoring kind filter.
-- Invalid: none of the resources will be selected. Ignoring namespace filter.`,
			wantMetricFilters: []string{
				`metric.type = "logging.googleapis.com/log_entry_count" AND resource.type = "k8s_cluster" AND resource.labels.project_id = "foo-project" AND resource.labels.location = "foo-location" AND resource.labels.cluster_name = "foo-cluster" AND metric.labels.log = one_of("cloudaudit.googleapis.com/activity", "cloudaudit.googleapis.com/data_access")`,
			},
			wantSupportMetricsFlag: false,
		},
		{
			name:            "nil kind and namespace filters",
			cluster:         cluster,
			kindFilter:      nil,
			namespaceFilter: nil,
			wantQuery: `resource.type="k8s_cluster"
resource.labels.project_id="foo-project"
resource.labels.location="foo-location"
resource.labels.cluster_name="foo-cluster"
(LOG_ID("cloudaudit.googleapis.com/activity") OR LOG_ID("cloudaudit.googleapis.com/data_access"))
protoPayload.serviceName="k8s.io"
protoPayload.methodName=~"\.(create|update|patch|delete|deletecollection|pods\.(exec|attach|portforward)\.get)$"`,
			wantMetricFilters: []string{
				`metric.type = "logging.googleapis.com/log_entry_count" AND resource.type = "k8s_cluster" AND resource.labels.project_id = "foo-project" AND resource.labels.location = "foo-location" AND resource.labels.cluster_name = "foo-cluster" AND metric.labels.log = one_of("cloudaudit.googleapis.com/activity", "cloudaudit.googleapis.com/data_access")`,
			},
			wantSupportMetricsFlag: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			sq := generateK8sAuditStructuredQuery(tc.cluster, tc.kindFilter, tc.namespaceFilter)
			gotQuery := sq.GenerateCloudLoggingQuery()
			if diff := cmp.Diff(tc.wantQuery, gotQuery); diff != "" {
				t.Errorf("GenerateCloudLoggingQuery() mismatch (-want +got):\n%s", diff)
			}

			gotMetrics := sq.GenerateMonitoringMetricFilters()
			if diff := cmp.Diff(tc.wantMetricFilters, gotMetrics); diff != "" {
				t.Errorf("GenerateMonitoringMetricFilters() mismatch (-want +got):\n%s", diff)
			}

			if sq.AllFiltersSupportMetrics() != tc.wantSupportMetricsFlag {
				t.Errorf("AllFiltersSupportMetrics() = %v, want %v", sq.AllFiltersSupportMetrics(), tc.wantSupportMetricsFlag)
			}
		})
	}
}

func TestGenerateK8sAuditStructuredQueryIsValid(t *testing.T) {
	testCases := []struct {
		Name            string
		Cluster         k8scommon.GoogleCloudClusterIdentity
		KindFilter      *gcpqueryutil.SetFilterParseResult
		NamespaceFilter *gcpqueryutil.SetFilterParseResult
	}{
		{
			Name: "ClusterScoped",
			Cluster: k8scommon.GoogleCloudClusterIdentity{
				ClusterName: "foo-cluster",
				ProjectID:   "foo-project",
				Location:    "foo-location",
			},
			KindFilter:      &gcpqueryutil.SetFilterParseResult{Additives: []string{"pods"}},
			NamespaceFilter: &gcpqueryutil.SetFilterParseResult{Additives: []string{"#cluster-scoped"}},
		},
		{
			Name: "Namespaced",
			Cluster: k8scommon.GoogleCloudClusterIdentity{
				ClusterName: "foo-cluster",
				ProjectID:   "foo-project",
				Location:    "foo-location",
			},
			KindFilter:      &gcpqueryutil.SetFilterParseResult{Additives: []string{"pods"}},
			NamespaceFilter: &gcpqueryutil.SetFilterParseResult{Additives: []string{"#namespaced"}},
		},
		{
			Name: "Namespaced with specific namespace",
			Cluster: k8scommon.GoogleCloudClusterIdentity{
				ClusterName: "foo-cluster",
				ProjectID:   "foo-project",
				Location:    "foo-location",
			},
			KindFilter:      &gcpqueryutil.SetFilterParseResult{Additives: []string{"pods"}},
			NamespaceFilter: &gcpqueryutil.SetFilterParseResult{Additives: []string{"default"}},
		},
		{
			Name: "Namespaced with multiple namespaces",
			Cluster: k8scommon.GoogleCloudClusterIdentity{
				ClusterName: "foo-cluster",
				ProjectID:   "foo-project",
				Location:    "foo-location",
			},
			KindFilter:      &gcpqueryutil.SetFilterParseResult{Additives: []string{"pods"}},
			NamespaceFilter: &gcpqueryutil.SetFilterParseResult{Additives: []string{"default", "kube-system"}},
		},
		{
			Name: "ClusterScoped with specific namespace",
			Cluster: k8scommon.GoogleCloudClusterIdentity{
				ClusterName: "foo-cluster",
				ProjectID:   "foo-project",
				Location:    "foo-location",
			},
			KindFilter:      &gcpqueryutil.SetFilterParseResult{Additives: []string{"pods"}},
			NamespaceFilter: &gcpqueryutil.SetFilterParseResult{Additives: []string{"#cluster-scoped", "default"}},
		},
		{
			Name: "ClusterScoped with multiple namespaces",
			Cluster: k8scommon.GoogleCloudClusterIdentity{
				ClusterName: "foo-cluster",
				ProjectID:   "foo-project",
				Location:    "foo-location",
			},
			KindFilter:      &gcpqueryutil.SetFilterParseResult{Additives: []string{"pods"}},
			NamespaceFilter: &gcpqueryutil.SetFilterParseResult{Additives: []string{"#cluster-scoped", "default", "kube-system"}},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.Name, func(t *testing.T) {
			query := generateK8sAuditStructuredQuery(tc.Cluster, tc.KindFilter, tc.NamespaceFilter).GenerateCloudLoggingQuery()
			err := gcp_test.IsValidLogQuery(t, query)
			if err != nil {
				t.Errorf("IsValidLogQuery error: %s", err.Error())
			}
		})
	}
}

func TestGCPK8sAuditLogListLogEntriesTask_DryRun(t *testing.T) {
	t.Parallel()
	startTime := time.Date(2025, time.January, 1, 1, 0, 0, 0, time.UTC)
	endTime := time.Date(2025, time.January, 1, 1, 1, 0, 0, time.UTC)

	cluster := k8scommon.GoogleCloudClusterIdentity{
		ClusterName: "test-cluster",
		ProjectID:   "test-project",
		Location:    "us-central1-a",
	}

	resourceNamesInput := gcpcommon.NewResourceNamesInput()
	clientFactory, err := googlecloud.NewClientFactory()
	if err != nil {
		t.Fatalf("failed to create ClientFactory: %v", err)
	}

	ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
	gotLogs, _, err := inspectiontest.Run(t, ctx, gcpK8sAuditLogListLogEntriesTask, inspectioncore.TaskModeDryRun, map[string]any{},
		tasktest.Given(gcpcommon.InputStartTimeTaskID.Ref(), startTime),
		tasktest.Given(gcpcommon.InputEndTimeTaskID.Ref(), endTime),
		tasktest.Given(gcpcommon.InputLoggingFilterResourceNameTaskID.Ref(), resourceNamesInput),
		// Dry run records the query without fetching logs.
		tasktest.Given[gcpcommon.LogFetcher](gcpcommon.LoggingFetcherTaskID.Ref(), nil),
		tasktest.Given(gcpcommon.APIClientFactoryTaskID.Ref(), clientFactory),
		tasktest.Given(gcpcommon.APIClientCallOptionsInjectorTaskID.Ref(), googlecloud.NewCallOptionInjector()),
		tasktest.Given(k8scommon.ClusterIdentityTaskID.Ref(), cluster),
		tasktest.Given(k8scommon.InputKindFilterTaskID.Ref(), &gcpqueryutil.SetFilterParseResult{Additives: []string{"pods"}}),
		tasktest.Given(k8scommon.InputNamespaceFilterTaskID.Ref(), &gcpqueryutil.SetFilterParseResult{Additives: []string{"#namespaced"}}),
	)
	if err != nil {
		t.Fatalf("dry run returned unexpected error: %v", err)
	}
	if len(gotLogs) != 0 {
		t.Errorf("dry run should return 0 logs, got %d", len(gotLogs))
	}

	metadata := khictx.MustGetValue(ctx, inspectionmetadata.MapContextKey)
	queryMetadata, found := typedmap.Get(metadata, inspectionmetadata.QueryMetadataKey)
	if !found {
		t.Fatalf("QueryMetadata not found in metadata")
	}

	serialized := queryMetadata.ToSerializable().([]*inspectionmetadata.QueryItem)
	if len(serialized) != 1 {
		t.Fatalf("expected 1 QueryItem, got %d", len(serialized))
	}

	wantQuery := `resource.type="k8s_cluster"
resource.labels.project_id="test-project"
resource.labels.location="us-central1-a"
resource.labels.cluster_name="test-cluster"
(LOG_ID("cloudaudit.googleapis.com/activity") OR LOG_ID("cloudaudit.googleapis.com/data_access"))
protoPayload.serviceName="k8s.io"
protoPayload.methodName=~"\.(create|update|patch|delete|deletecollection|pods\.(exec|attach|portforward)\.get)$"
protoPayload.methodName=~"\.(pods)\."
protoPayload.resourceName:"namespaces/"
timestamp >= "2025-01-01T01:00:00+0000"
timestamp <= "2025-01-01T01:01:00+0000"`

	if diff := cmp.Diff(wantQuery, serialized[0].Query); diff != "" {
		t.Errorf("query mismatch (-want +got):\n%s", diff)
	}
	if serialized[0].Name != "K8s audit logs" {
		t.Errorf("query name mismatch: got %q, want %q", serialized[0].Name, "K8s audit logs")
	}
}
