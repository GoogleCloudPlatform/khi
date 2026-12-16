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

package caik8s_impl

import (
	"context"
	"errors"
	"net"
	"slices"
	"sync"
	"testing"
	"time"

	assetpb "cloud.google.com/go/asset/apiv1/assetpb"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"golang.org/x/oauth2"
	"google.golang.org/api/option"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud"
	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/gcpqueryutil"
	inspectiontest "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/test"
	tasktest "github.com/GoogleCloudPlatform/khi/pkg/core/task/test"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/k8scommon"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

const (
	regionalClusterAssetName     = "//container.googleapis.com/projects/test-project/locations/us-central1-a/clusters/test-cluster"
	zonalClusterAssetName        = "//container.googleapis.com/projects/test-project/zones/us-central1-a/clusters/test-cluster"
	siblingClusterAssetName      = "//container.googleapis.com/projects/test-project/locations/us-central1-a/clusters/test-cluster-2"
	defaultNamespaceAssetName    = regionalClusterAssetName + "/k8s/namespaces/default"
	kubeSystemNamespaceAssetName = regionalClusterAssetName + "/k8s/namespaces/kube-system"
	podAssetName                 = defaultNamespaceAssetName + "/pods/pod-1"
	zonalPodAssetName            = zonalClusterAssetName + "/k8s/namespaces/default/pods/pod-1"
	siblingPodAssetName          = siblingClusterAssetName + "/k8s/namespaces/default/pods/pod-1"
	kubeSystemPodAssetName       = kubeSystemNamespaceAssetName + "/pods/pod-1"
	nodeAssetName                = regionalClusterAssetName + "/k8s/nodes/node-1"
)

type mockAssetServer struct {
	assetpb.UnimplementedAssetServiceServer

	listAssets []*assetpb.Asset
	listErr    error

	mu           sync.Mutex
	listRequests []*assetpb.ListAssetsRequest
}

func (m *mockAssetServer) recordedListRequests() []*assetpb.ListAssetsRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.listRequests)
}

func (m *mockAssetServer) ListAssets(_ context.Context, req *assetpb.ListAssetsRequest) (*assetpb.ListAssetsResponse, error) {
	m.mu.Lock()
	m.listRequests = append(m.listRequests, req)
	m.mu.Unlock()

	if m.listErr != nil {
		return nil, m.listErr
	}
	return &assetpb.ListAssetsResponse{Assets: m.listAssets}, nil
}

func setupMockServer(t *testing.T, srv *mockAssetServer) *googlecloud.ClientFactory {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to create listener: %v", err)
	}

	grpcServer := grpc.NewServer()
	assetpb.RegisterAssetServiceServer(grpcServer, srv)
	go func() {
		_ = grpcServer.Serve(listener)
	}()
	t.Cleanup(func() {
		grpcServer.Stop()
		_ = listener.Close()
	})

	factory, err := googlecloud.NewClientFactory(func(f *googlecloud.ClientFactory) error {
		f.ClientOptions = append(f.ClientOptions, func(opts []option.ClientOption, _ googlecloud.ResourceContainer) ([]option.ClientOption, error) {
			return append(opts,
				option.WithEndpoint(listener.Addr().String()),
				option.WithTokenSource(oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "dummy"})),
				option.WithGRPCDialOption(grpc.WithTransportCredentials(insecure.NewCredentials())),
			), nil
		})
		return nil
	})
	if err != nil {
		t.Fatalf("failed to create client factory: %v", err)
	}
	t.Cleanup(func() {
		_ = factory.Close()
	})

	return factory
}

func newPodAsset(t *testing.T, name string, updateTime time.Time) *assetpb.Asset {
	t.Helper()
	podData, err := structpb.NewStruct(map[string]any{
		"apiVersion": "v1",
		"kind":       "Pod",
		"metadata": map[string]any{
			"name":      "pod-1",
			"namespace": "default",
		},
	})
	if err != nil {
		t.Fatalf("failed to create structpb: %v", err)
	}
	return &assetpb.Asset{
		Name:       name,
		AssetType:  "k8s.io/Pod",
		UpdateTime: timestamppb.New(updateTime),
		Resource:   &assetpb.Resource{Data: podData},
	}
}

// Emits both the regional (locations/) and zonal (zones/) CAI naming forms for a cluster.
func TestClusterAssetNameCandidates(t *testing.T) {
	cluster := k8scommon.GoogleCloudClusterIdentity{
		ProjectID:   "test-project",
		ClusterName: "test-cluster",
		Location:    "us-central1-a",
	}
	want := []string{regionalClusterAssetName, zonalClusterAssetName}
	got := clusterAssetNameCandidates(cluster)
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("clusterAssetNameCandidates() mismatch (-want +got):\n%s", diff)
	}
}

func TestFilterAssetTypesByNamespaceFilter(t *testing.T) {
	allDefaults := defaultAssetTypes()
	var wantClusterScoped, wantNamespaced []string
	for _, assetType := range allDefaults {
		if _, ok := clusterScopedAssetTypes[assetType]; ok {
			wantClusterScoped = append(wantClusterScoped, assetType)
		} else {
			wantNamespaced = append(wantNamespaced, assetType)
		}
	}
	if len(wantClusterScoped) != 8 || len(wantNamespaced) != 19 {
		t.Fatalf("unexpected default scope split: clusterScoped=%d, namespaced=%d", len(wantClusterScoped), len(wantNamespaced))
	}

	testCases := []struct {
		name   string
		filter *gcpqueryutil.SetFilterParseResult
		want   []string
	}{
		// Keeps all 27 asset types when the subtractive filter excludes neither scope.
		{
			name:   "subtract mode excluding one namespace keeps all asset types",
			filter: &gcpqueryutil.SetFilterParseResult{SubtractMode: true, Subtractives: []string{"kube-system"}},
			want:   allDefaults,
		},
		// Drops all 8 cluster-scoped asset types when #cluster-scoped is subtracted.
		{
			name:   "subtract mode excluding #cluster-scoped keeps only namespaced types",
			filter: &gcpqueryutil.SetFilterParseResult{SubtractMode: true, Subtractives: []string{"#cluster-scoped"}},
			want:   wantNamespaced,
		},
		// Drops all 19 namespaced asset types when #namespaced is subtracted.
		{
			name:   "subtract mode excluding #namespaced keeps only cluster-scoped types",
			filter: &gcpqueryutil.SetFilterParseResult{SubtractMode: true, Subtractives: []string{"#namespaced"}},
			want:   wantClusterScoped,
		},
		// Returns empty when both #cluster-scoped and #namespaced are subtracted.
		{
			name:   "subtract mode excluding both scopes returns empty",
			filter: &gcpqueryutil.SetFilterParseResult{SubtractMode: true, Subtractives: []string{"#cluster-scoped", "#namespaced"}},
			want:   nil,
		},
		// Keeps only cluster-scoped asset types when additive mode selects #cluster-scoped only.
		{
			name:   "additive mode with #cluster-scoped keeps only cluster-scoped types",
			filter: &gcpqueryutil.SetFilterParseResult{Additives: []string{"#cluster-scoped"}},
			want:   wantClusterScoped,
		},
		// Keeps only namespaced asset types when additive mode selects specific namespaces only.
		{
			name:   "additive mode with specific namespace keeps only namespaced types",
			filter: &gcpqueryutil.SetFilterParseResult{Additives: []string{"default"}},
			want:   wantNamespaced,
		},
		// Keeps both scopes when additive mode includes both #cluster-scoped and a namespace.
		{
			name:   "additive mode with #cluster-scoped and namespace keeps all asset types",
			filter: &gcpqueryutil.SetFilterParseResult{Additives: []string{"#cluster-scoped", "default"}},
			want:   allDefaults,
		},
		// Returns empty when additive mode lists no entries.
		{
			name:   "additive mode with empty list returns empty",
			filter: &gcpqueryutil.SetFilterParseResult{Additives: []string{}},
			want:   nil,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := filterAssetTypesByNamespaceFilter(allDefaults, tc.filter)
			if diff := cmp.Diff(tc.want, got, cmpopts.EquateEmpty()); diff != "" {
				t.Errorf("filterAssetTypesByNamespaceFilter() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestResolveClusterResourceListTarget(t *testing.T) {
	completeCluster := k8scommon.GoogleCloudClusterIdentity{
		ProjectID:   "test-project",
		ClusterName: "test-cluster",
		Location:    "us-central1-a",
	}

	testCases := []struct {
		name            string
		cluster         k8scommon.GoogleCloudClusterIdentity
		kindFilter      *gcpqueryutil.SetFilterParseResult
		namespaceFilter *gcpqueryutil.SetFilterParseResult
		wantSkip        bool
		wantAssetTypes  []string
	}{
		// Skips when cluster identity is incomplete.
		{
			name:            "skips incomplete cluster",
			cluster:         k8scommon.GoogleCloudClusterIdentity{ProjectID: "test-project"},
			kindFilter:      &gcpqueryutil.SetFilterParseResult{Additives: []string{"pod"}},
			namespaceFilter: &gcpqueryutil.SetFilterParseResult{Additives: []string{"default"}},
			wantSkip:        true,
		},
		// Skips when kindFilter contains a validation error.
		{
			name:            "skips kind filter validation error",
			cluster:         completeCluster,
			kindFilter:      &gcpqueryutil.SetFilterParseResult{ValidationError: "bad kind"},
			namespaceFilter: &gcpqueryutil.SetFilterParseResult{Additives: []string{"default"}},
			wantSkip:        true,
		},
		// Skips when namespaceFilter contains a validation error.
		{
			name:            "skips namespace filter validation error",
			cluster:         completeCluster,
			kindFilter:      &gcpqueryutil.SetFilterParseResult{Additives: []string{"pod"}},
			namespaceFilter: &gcpqueryutil.SetFilterParseResult{ValidationError: "bad namespace"},
			wantSkip:        true,
		},
		// Skips when scope pre-filtering eliminates every requested asset type.
		{
			name:            "skips when cluster-scoped kind conflicts with namespaced-only filter",
			cluster:         completeCluster,
			kindFilter:      &gcpqueryutil.SetFilterParseResult{Additives: []string{"node"}},
			namespaceFilter: &gcpqueryutil.SetFilterParseResult{Additives: []string{"default"}},
			wantSkip:        true,
		},
		// Does not force k8s.io/Namespace into AssetTypes when only pods are requested.
		{
			name:            "does not force Namespace asset type when omitted by kind filter",
			cluster:         completeCluster,
			kindFilter:      &gcpqueryutil.SetFilterParseResult{Additives: []string{"pod"}},
			namespaceFilter: &gcpqueryutil.SetFilterParseResult{SubtractMode: true},
			wantAssetTypes:  []string{"k8s.io/Pod"},
		},
		// Omits k8s.io/Node when #cluster-scoped is excluded while keeping k8s.io/Pod.
		{
			name:            "pre-filters excluded scope from requested kinds",
			cluster:         completeCluster,
			kindFilter:      &gcpqueryutil.SetFilterParseResult{Additives: []string{"node", "pod"}},
			namespaceFilter: &gcpqueryutil.SetFilterParseResult{SubtractMode: true, Subtractives: []string{"#cluster-scoped"}},
			wantAssetTypes:  []string{"k8s.io/Pod"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			target, skip, err := resolveClusterResourceListTarget(tc.cluster, tc.kindFilter, tc.namespaceFilter)
			if err != nil {
				t.Fatalf("resolveClusterResourceListTarget() unexpected error: %v", err)
			}
			if skip != tc.wantSkip {
				t.Fatalf("skip = %v, want %v", skip, tc.wantSkip)
			}
			if tc.wantSkip {
				return
			}
			if target.ProjectID != "test-project" {
				t.Errorf("ProjectID = %q, want %q", target.ProjectID, "test-project")
			}
			if target.Parent != "projects/test-project" {
				t.Errorf("Parent = %q, want %q", target.Parent, "projects/test-project")
			}
			if target.ProgressLabel == "" {
				t.Errorf("ProgressLabel is empty")
			}
			if diff := cmp.Diff(tc.wantAssetTypes, target.AssetTypes); diff != "" {
				t.Errorf("AssetTypes mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestClusterResourceListTarget_Match(t *testing.T) {
	cluster := k8scommon.GoogleCloudClusterIdentity{
		ProjectID:   "test-project",
		ClusterName: "test-cluster",
		Location:    "us-central1-a",
	}
	target, skip, err := resolveClusterResourceListTarget(
		cluster,
		&gcpqueryutil.SetFilterParseResult{SubtractMode: true},
		&gcpqueryutil.SetFilterParseResult{SubtractMode: true, Subtractives: []string{"kube-system"}},
	)
	if err != nil || skip {
		t.Fatalf("unexpected resolver result: skip=%v, err=%v", skip, err)
	}

	testCases := []struct {
		name  string
		asset *assetpb.Asset
		want  bool
	}{
		// Accepts a pod under the regional cluster path in an allowed namespace.
		{name: "regional pod in allowed namespace", asset: &assetpb.Asset{Name: podAssetName}, want: true},
		// Accepts a pod under the zonal cluster path in an allowed namespace.
		{name: "zonal pod in allowed namespace", asset: &assetpb.Asset{Name: zonalPodAssetName}, want: true},
		// Rejects a pod belonging to a sibling cluster sharing the same name prefix.
		{name: "sibling cluster prefix pod rejected", asset: &assetpb.Asset{Name: siblingPodAssetName}, want: false},
		// Rejects a pod in a different project.
		{name: "different project rejected", asset: &assetpb.Asset{Name: "//container.googleapis.com/projects/other/locations/us-central1-a/clusters/test-cluster/k8s/namespaces/default/pods/p"}, want: false},
		// Rejects a pod in a subtracted namespace.
		{name: "excluded namespace pod rejected", asset: &assetpb.Asset{Name: kubeSystemPodAssetName}, want: false},
		// Accepts a cluster-scoped Node when #cluster-scoped is allowed.
		{name: "cluster-scoped node accepted", asset: &assetpb.Asset{Name: nodeAssetName}, want: true},
		// Keeps Namespace objects because Namespace itself is cluster-scoped in Kubernetes.
		{name: "cluster-scoped namespace object kept", asset: &assetpb.Asset{Name: kubeSystemNamespaceAssetName}, want: true},
		// Rejects the cluster resource itself without a /k8s/ segment.
		{name: "cluster resource without k8s segment rejected", asset: &assetpb.Asset{Name: regionalClusterAssetName}, want: false},
		// Safely rejects nil assets.
		{name: "nil asset rejected", asset: nil, want: false},
		// Safely rejects assets with an empty name.
		{name: "empty asset name rejected", asset: &assetpb.Asset{}, want: false},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := target.Match(tc.asset); got != tc.want {
				t.Errorf("Match(%v) = %v, want %v", tc.asset, got, tc.want)
			}
		})
	}
}

func TestClusterResourceSuite_FetcherTask(t *testing.T) {
	startTime := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	updateTime := startTime.Add(-5 * time.Minute)

	completeCluster := k8scommon.GoogleCloudClusterIdentity{
		ProjectID:   "test-project",
		ClusterName: "test-cluster",
		Location:    "us-central1-a",
	}

	testCases := []struct {
		name             string
		taskMode         inspectioncore.InspectionTaskModeType
		cluster          k8scommon.GoogleCloudClusterIdentity
		kindFilter       *gcpqueryutil.SetFilterParseResult
		namespaceFilter  *gcpqueryutil.SetFilterParseResult
		listErr          error
		wantNames        []string
		wantRequestCount int
		wantAssetTypes   []string
	}{
		// Returns empty without querying CAI in DryRun mode.
		{
			name:            "returns empty on DryRun mode",
			taskMode:        inspectioncore.TaskModeDryRun,
			cluster:         completeCluster,
			kindFilter:      &gcpqueryutil.SetFilterParseResult{Additives: []string{"pod"}},
			namespaceFilter: &gcpqueryutil.SetFilterParseResult{Additives: []string{"#namespaced"}},
		},
		// Returns empty without querying CAI when cluster identity is incomplete.
		{
			name:            "returns empty when cluster identity is incomplete",
			taskMode:        inspectioncore.TaskModeRun,
			cluster:         k8scommon.GoogleCloudClusterIdentity{ProjectID: "test-project", Location: "us-central1-a"},
			kindFilter:      &gcpqueryutil.SetFilterParseResult{Additives: []string{"pod"}},
			namespaceFilter: &gcpqueryutil.SetFilterParseResult{Additives: []string{"#namespaced"}},
		},
		// Returns empty without querying CAI when the namespace filter has a validation error.
		{
			name:            "returns empty when namespace filter is invalid",
			taskMode:        inspectioncore.TaskModeRun,
			cluster:         completeCluster,
			kindFilter:      &gcpqueryutil.SetFilterParseResult{Additives: []string{"pod"}},
			namespaceFilter: &gcpqueryutil.SetFilterParseResult{ValidationError: "invalid"},
		},
		// Issues a single ListAssets RPC at startTime and keeps only matching cluster and namespace pods.
		{
			name:             "lists assets at startTime and filters by cluster and namespace",
			taskMode:         inspectioncore.TaskModeRun,
			cluster:          completeCluster,
			kindFilter:       &gcpqueryutil.SetFilterParseResult{Additives: []string{"pod"}},
			namespaceFilter:  &gcpqueryutil.SetFilterParseResult{Additives: []string{"default"}},
			wantNames:        []string{podAssetName, zonalPodAssetName},
			wantRequestCount: 1,
			wantAssetTypes:   []string{"k8s.io/Pod"},
		},
		// Returns empty without an error when CAI ListAssets fails.
		{
			name:             "returns empty without an error when ListAssets fails",
			taskMode:         inspectioncore.TaskModeRun,
			cluster:          completeCluster,
			kindFilter:       &gcpqueryutil.SetFilterParseResult{Additives: []string{"pod"}},
			namespaceFilter:  &gcpqueryutil.SetFilterParseResult{Additives: []string{"default"}},
			listErr:          errors.New("permission denied"),
			wantRequestCount: 1,
			wantAssetTypes:   []string{"k8s.io/Pod"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			mockServer := &mockAssetServer{
				listAssets: []*assetpb.Asset{
					newPodAsset(t, podAssetName, updateTime),
					newPodAsset(t, zonalPodAssetName, updateTime),
					newPodAsset(t, siblingPodAssetName, updateTime),
					newPodAsset(t, kubeSystemPodAssetName, updateTime),
				},
				listErr: tc.listErr,
			}
			factory := setupMockServer(t, mockServer)

			ctx := inspectiontest.WithDefaultTestInspectionTaskContext(t.Context())
			got, _, err := inspectiontest.Run(t, ctx, clusterResourceSuite.FetcherTask, tc.taskMode, map[string]any{},
				tasktest.Given(gcpcommon.InputStartTimeTaskID.Ref(), startTime),
				tasktest.Given(gcpcommon.APIClientFactoryTaskID.Ref(), factory),
				tasktest.Given(gcpcommon.APIClientCallOptionsInjectorTaskID.Ref(), googlecloud.NewCallOptionInjector()),
				tasktest.Given(k8scommon.ClusterIdentityTaskID.Ref(), tc.cluster),
				tasktest.Given(k8scommon.InputKindFilterTaskID.Ref(), tc.kindFilter),
				tasktest.Given(k8scommon.InputNamespaceFilterTaskID.Ref(), tc.namespaceFilter),
			)
			if err != nil {
				t.Fatalf("FetcherTask unexpected error: %v", err)
			}

			var gotNames []string
			for _, s := range got {
				gotNames = append(gotNames, s.TemporalAsset.GetAsset().GetName())
			}
			if diff := cmp.Diff(tc.wantNames, gotNames, cmpopts.EquateEmpty()); diff != "" {
				t.Errorf("snapshot names mismatch (-want +got):\n%s", diff)
			}

			reqs := mockServer.recordedListRequests()
			if len(reqs) != tc.wantRequestCount {
				t.Fatalf("ListAssets request count = %d, want %d", len(reqs), tc.wantRequestCount)
			}
			if len(reqs) > 0 {
				if reqs[0].Parent != "projects/test-project" {
					t.Errorf("Parent = %q, want projects/test-project", reqs[0].Parent)
				}
				if diff := cmp.Diff(tc.wantAssetTypes, reqs[0].AssetTypes); diff != "" {
					t.Errorf("AssetTypes mismatch (-want +got):\n%s", diff)
				}
				if reqs[0].ReadTime == nil || !reqs[0].ReadTime.AsTime().Equal(startTime) {
					t.Errorf("ReadTime = %v, want %v", reqs[0].ReadTime, startTime)
				}
			}
		})
	}
}

func TestResolveAssetTypes(t *testing.T) {
	allDefaults := defaultAssetTypes()

	var defaultWithoutPod []string
	for _, at := range allDefaults {
		if at != "k8s.io/Pod" {
			defaultWithoutPod = append(defaultWithoutPod, at)
		}
	}

	testCases := []struct {
		name   string
		filter *gcpqueryutil.SetFilterParseResult
		want   []string
	}{
		// Ignores unmapped custom kinds in subtract mode and returns all default asset types.
		{
			name: "subtract mode with unmapped kind returns all default types",
			filter: &gcpqueryutil.SetFilterParseResult{
				SubtractMode: true,
				Subtractives: []string{"custom.io/CustomResource"},
			},
			want: allDefaults,
		},
		// Returns nil when the kind filter has a validation error.
		{
			name: "validation error returns nil",
			filter: &gcpqueryutil.SetFilterParseResult{
				ValidationError: "invalid filter",
			},
			want: nil,
		},
		// Returns all default asset types when subtract mode has no exclusions.
		{
			name: "subtract mode with empty subtractives returns all default types",
			filter: &gcpqueryutil.SetFilterParseResult{
				SubtractMode: true,
				Subtractives: []string{},
			},
			want: allDefaults,
		},
		// Excludes k8s.io/Pod in subtract mode.
		{
			name: "subtract mode with pod returns default types without pod",
			filter: &gcpqueryutil.SetFilterParseResult{
				SubtractMode: true,
				Subtractives: []string{"pod"},
			},
			want: defaultWithoutPod,
		},
		// Returns sorted asset types matching the requested additive kinds.
		{
			name: "additive mode with pod and deployment returns mapped asset types",
			filter: &gcpqueryutil.SetFilterParseResult{
				SubtractMode: false,
				Additives:    []string{"pod", "deployment"},
			},
			want: []string{"apps.k8s.io/Deployment", "k8s.io/Pod"},
		},
		// Returns nil when additive mode lists no kinds.
		{
			name: "additive mode with empty additives returns nil",
			filter: &gcpqueryutil.SetFilterParseResult{
				SubtractMode: false,
				Additives:    []string{},
			},
			want: nil,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveAssetTypes(tc.filter)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("resolveAssetTypes() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestMatchesNamespaceFilter(t *testing.T) {
	testCases := []struct {
		name      string
		filter    *gcpqueryutil.SetFilterParseResult
		namespace string
		want      bool
	}{
		// Matches a namespace not listed in subtractives.
		{
			name: "subtract mode matches non-excluded namespace",
			filter: &gcpqueryutil.SetFilterParseResult{
				SubtractMode: true,
				Subtractives: []string{"kube-system"},
			},
			namespace: "default",
			want:      true,
		},
		// Excludes a namespace listed in subtractives.
		{
			name: "subtract mode excludes specified namespace",
			filter: &gcpqueryutil.SetFilterParseResult{
				SubtractMode: true,
				Subtractives: []string{"kube-system"},
			},
			namespace: "kube-system",
			want:      false,
		},
		// Excludes cluster-scoped resources when #cluster-scoped is subtracted.
		{
			name: "subtract mode excludes cluster-scoped when #cluster-scoped is subtracted",
			filter: &gcpqueryutil.SetFilterParseResult{
				SubtractMode: true,
				Subtractives: []string{"#cluster-scoped"},
			},
			namespace: "",
			want:      false,
		},
		// Keeps namespaced resources when only #cluster-scoped is subtracted.
		{
			name: "subtract mode includes namespaced when #cluster-scoped is subtracted",
			filter: &gcpqueryutil.SetFilterParseResult{
				SubtractMode: true,
				Subtractives: []string{"#cluster-scoped"},
			},
			namespace: "default",
			want:      true,
		},
		// Excludes namespaced resources when #namespaced is subtracted.
		{
			name: "subtract mode excludes namespaced when #namespaced is subtracted",
			filter: &gcpqueryutil.SetFilterParseResult{
				SubtractMode: true,
				Subtractives: []string{"#namespaced"},
			},
			namespace: "default",
			want:      false,
		},
		// Keeps cluster-scoped resources when only #namespaced is subtracted.
		{
			name: "subtract mode includes cluster-scoped when #namespaced is subtracted",
			filter: &gcpqueryutil.SetFilterParseResult{
				SubtractMode: true,
				Subtractives: []string{"#namespaced"},
			},
			namespace: "",
			want:      true,
		},
		// Matches cluster-scoped resources when #cluster-scoped is listed in additives.
		{
			name: "additive mode matches cluster-scoped when #cluster-scoped is specified",
			filter: &gcpqueryutil.SetFilterParseResult{
				Additives: []string{"#cluster-scoped"},
			},
			namespace: "",
			want:      true,
		},
		// Rejects namespaced resources when only #cluster-scoped is listed in additives.
		{
			name: "additive mode does not match namespaced when #cluster-scoped is specified",
			filter: &gcpqueryutil.SetFilterParseResult{
				Additives: []string{"#cluster-scoped"},
			},
			namespace: "default",
			want:      false,
		},
		// Matches any namespace when #namespaced is listed in additives.
		{
			name: "additive mode matches namespaced when #namespaced is specified",
			filter: &gcpqueryutil.SetFilterParseResult{
				Additives: []string{"#namespaced"},
			},
			namespace: "default",
			want:      true,
		},
		// Rejects cluster-scoped resources when only #namespaced is listed in additives.
		{
			name: "additive mode does not match cluster-scoped when #namespaced is specified",
			filter: &gcpqueryutil.SetFilterParseResult{
				Additives: []string{"#namespaced"},
			},
			namespace: "",
			want:      false,
		},
		// Matches a namespace explicitly listed in additives.
		{
			name: "additive mode matches specified namespace",
			filter: &gcpqueryutil.SetFilterParseResult{
				Additives: []string{"default"},
			},
			namespace: "default",
			want:      true,
		},
		// Rejects a namespace omitted from additives.
		{
			name: "additive mode does not match unspecified namespace",
			filter: &gcpqueryutil.SetFilterParseResult{
				Additives: []string{"default"},
			},
			namespace: "kube-system",
			want:      false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := matchesNamespaceFilter(tc.filter, tc.namespace)
			if got != tc.want {
				t.Errorf("matchesNamespaceFilter(%v, %q) = %v, want %v", tc.filter, tc.namespace, got, tc.want)
			}
		})
	}
}
