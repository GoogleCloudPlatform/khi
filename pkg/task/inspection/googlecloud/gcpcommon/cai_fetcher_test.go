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

package gcpcommon

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	assetpb "cloud.google.com/go/asset/apiv1/assetpb"
	"github.com/google/go-cmp/cmp"
	"golang.org/x/oauth2"
	"google.golang.org/api/option"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud"
	inspectionmetadata "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/metadata"
	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/progress"
	"github.com/GoogleCloudPlatform/khi/pkg/parameters"
)

type mockCAIAssetServer struct {
	assetpb.UnimplementedAssetServiceServer

	listPages     map[string]*assetpb.ListAssetsResponse
	listAssets    []*assetpb.Asset
	listErr       error
	onListRequest func(req *assetpb.ListAssetsRequest)

	mu               sync.Mutex
	listRequests     []*assetpb.ListAssetsRequest
	incomingMetadata []metadata.MD
}

func (m *mockCAIAssetServer) recordedListRequests() []*assetpb.ListAssetsRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.listRequests)
}

func (m *mockCAIAssetServer) recordedMetadata() []metadata.MD {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.incomingMetadata)
}

func (m *mockCAIAssetServer) ListAssets(ctx context.Context, req *assetpb.ListAssetsRequest) (*assetpb.ListAssetsResponse, error) {
	m.mu.Lock()
	m.listRequests = append(m.listRequests, req)
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		m.incomingMetadata = append(m.incomingMetadata, md)
	}
	callback := m.onListRequest
	m.mu.Unlock()

	if callback != nil {
		callback(req)
	}
	if m.listErr != nil {
		return nil, m.listErr
	}
	if m.listPages != nil {
		resp, ok := m.listPages[req.PageToken]
		if !ok {
			return &assetpb.ListAssetsResponse{}, nil
		}
		return resp, nil
	}
	return &assetpb.ListAssetsResponse{Assets: m.listAssets}, nil
}

// setupMockCAIServer starts srv on a local gRPC listener and returns a client factory that connects to it.
// The asset clients created by the factory also apply dialOptions.
func setupMockCAIServer(t *testing.T, srv *mockCAIAssetServer, dialOptions ...grpc.DialOption) *googlecloud.ClientFactory {
	t.Helper()
	return setupMockGRPCServer(t, func(grpcServer *grpc.Server) {
		assetpb.RegisterAssetServiceServer(grpcServer, srv)
	}, dialOptions...)
}

// setupMockGRPCServer starts a local gRPC server that serves the services added by register, and returns a client
// factory whose clients connect to it. The clients created by the factory also apply dialOptions.
func setupMockGRPCServer(t *testing.T, register func(grpcServer *grpc.Server), dialOptions ...grpc.DialOption) *googlecloud.ClientFactory {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to create listener: %v", err)
	}

	grpcServer := grpc.NewServer()
	register(grpcServer)
	go func() {
		_ = grpcServer.Serve(listener)
	}()
	t.Cleanup(func() {
		grpcServer.Stop()
		_ = listener.Close()
	})

	factory, err := googlecloud.NewClientFactory(func(f *googlecloud.ClientFactory) error {
		f.ClientOptions = append(f.ClientOptions, func(opts []option.ClientOption, _ googlecloud.ResourceContainer) ([]option.ClientOption, error) {
			opts = append(opts,
				option.WithEndpoint(listener.Addr().String()),
				option.WithTokenSource(oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "dummy"})),
				option.WithGRPCDialOption(grpc.WithTransportCredentials(insecure.NewCredentials())),
			)
			for _, dialOption := range dialOptions {
				opts = append(opts, option.WithGRPCDialOption(dialOption))
			}
			return opts, nil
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

// cancelAfterUnaryRPC returns a dial option that calls cancel right after every unary RPC returned to the client.
// It reproduces a cancellation that arrives while the outcome of the RPC is already on its way back.
func cancelAfterUnaryRPC(cancel context.CancelFunc) grpc.DialOption {
	return grpc.WithChainUnaryInterceptor(func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		err := invoker(ctx, method, req, reply, cc, opts...)
		cancel()
		return err
	})
}

type metadataInjectOption struct {
	key   string
	value string
}

var _ googlecloud.CallOptionInjectorOption = (*metadataInjectOption)(nil)

func (m *metadataInjectOption) ApplyToCallContext(ctx context.Context, _ googlecloud.ResourceContainer) context.Context {
	return metadata.AppendToOutgoingContext(ctx, m.key, m.value)
}

func (m *metadataInjectOption) ApplyToRawHTTPHeader(_ http.Header, _ googlecloud.ResourceContainer) {}

func TestCAIFetcher_ListAssets(t *testing.T) {
	readTime := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)

	testCases := []struct {
		name           string
		pages          map[string]*assetpb.ListAssetsResponse
		req            CAIListAssetsRequest
		nilHandler     bool
		wantNames      []string
		wantPageTokens []string
		wantReadTime   *time.Time
	}{
		// Streams assets across multiple pages and forwards all request fields including ReadTime and PageSize.
		{
			name: "paginates across multiple pages with read time",
			pages: map[string]*assetpb.ListAssetsResponse{
				"": {
					Assets:        []*assetpb.Asset{{Name: "asset-1"}, {Name: "asset-2"}},
					NextPageToken: "page-2",
				},
				"page-2": {
					Assets: []*assetpb.Asset{{Name: "asset-3"}},
				},
			},
			req: CAIListAssetsRequest{
				Parent:      "projects/test-project",
				ReadTime:    readTime,
				AssetTypes:  []string{"k8s.io/Pod", "k8s.io/Node"},
				ContentType: assetpb.ContentType_RESOURCE,
			},
			wantNames:      []string{"asset-1", "asset-2", "asset-3"},
			wantPageTokens: []string{"", "page-2"},
			wantReadTime:   &readTime,
		},
		// Omits ReadTime from the RPC request when ReadTime is zero and completes cleanly with a nil handler.
		{
			name: "omits zero read time and allows nil handler",
			pages: map[string]*assetpb.ListAssetsResponse{
				"": {
					Assets: []*assetpb.Asset{{Name: "asset-1"}},
				},
			},
			req: CAIListAssetsRequest{
				Parent:      "projects/test-project",
				AssetTypes:  []string{"k8s.io/Pod"},
				ContentType: assetpb.ContentType_CONTENT_TYPE_UNSPECIFIED,
			},
			nilHandler:     true,
			wantNames:      nil,
			wantPageTokens: []string{""},
			wantReadTime:   nil,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			mockServer := &mockCAIAssetServer{listPages: tc.pages}
			factory := setupMockCAIServer(t, mockServer)
			fetcher := NewCAIFetcher(factory, googlecloud.NewCallOptionInjector(), "test-project")

			var gotNames []string
			var handle func(*assetpb.Asset)
			if !tc.nilHandler {
				handle = func(asset *assetpb.Asset) {
					gotNames = append(gotNames, asset.GetName())
				}
			}

			if err := fetcher.ListAssets(t.Context(), tc.req, handle); err != nil {
				t.Fatalf("ListAssets() unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.wantNames, gotNames); diff != "" {
				t.Errorf("handled asset names mismatch (-want +got):\n%s", diff)
			}

			reqs := mockServer.recordedListRequests()
			var gotTokens []string
			for _, r := range reqs {
				gotTokens = append(gotTokens, r.PageToken)
				if r.Parent != tc.req.Parent {
					t.Errorf("request parent = %q, want %q", r.Parent, tc.req.Parent)
				}
				if diff := cmp.Diff(tc.req.AssetTypes, r.AssetTypes); diff != "" {
					t.Errorf("request assetTypes mismatch (-want +got):\n%s", diff)
				}
				if r.ContentType != tc.req.ContentType {
					t.Errorf("request contentType = %v, want %v", r.ContentType, tc.req.ContentType)
				}
				if r.PageSize != MaxCAIListAssetsPageSize {
					t.Errorf("request pageSize = %d, want %d", r.PageSize, MaxCAIListAssetsPageSize)
				}
				if tc.wantReadTime == nil {
					if r.ReadTime != nil {
						t.Errorf("request readTime = %v, want nil", r.ReadTime)
					}
				} else if r.ReadTime == nil || !r.ReadTime.AsTime().Equal(*tc.wantReadTime) {
					t.Errorf("request readTime = %v, want %v", r.ReadTime, *tc.wantReadTime)
				}
			}
			if diff := cmp.Diff(tc.wantPageTokens, gotTokens); diff != "" {
				t.Errorf("page tokens mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestCAIFetcher_QuotaProjectResolution(t *testing.T) {
	customQuotaProject := "custom-quota-project"
	emptyQuotaProject := ""

	testCases := []struct {
		name               string
		authQuotaProjectID *string
		defaultProjectID   string
		wantUserProject    string
	}{
		// Uses Auth.QuotaProjectID as x-goog-user-project when configured.
		{
			name:               "prioritizes parameters.Auth.QuotaProjectID when set",
			authQuotaProjectID: &customQuotaProject,
			defaultProjectID:   "cluster-project",
			wantUserProject:    "custom-quota-project",
		},
		// Falls back to the default cluster project when Auth.QuotaProjectID is nil.
		{
			name:               "falls back to cluster project when Auth.QuotaProjectID is nil",
			authQuotaProjectID: nil,
			defaultProjectID:   "cluster-project",
			wantUserProject:    "cluster-project",
		},
		// Falls back to the default cluster project when Auth.QuotaProjectID is empty.
		{
			name:               "falls back to cluster project when Auth.QuotaProjectID is empty",
			authQuotaProjectID: &emptyQuotaProject,
			defaultProjectID:   "cluster-project",
			wantUserProject:    "cluster-project",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			origQuota := parameters.Auth.QuotaProjectID
			parameters.Auth.QuotaProjectID = tc.authQuotaProjectID
			t.Cleanup(func() {
				parameters.Auth.QuotaProjectID = origQuota
			})

			mockServer := &mockCAIAssetServer{}
			factory := setupMockCAIServer(t, mockServer)

			fetcher := NewCAIFetcher(factory, googlecloud.NewCallOptionInjector(), tc.defaultProjectID)
			err := fetcher.ListAssets(t.Context(), CAIListAssetsRequest{
				Parent:      fmt.Sprintf("projects/%s", tc.defaultProjectID),
				AssetTypes:  []string{"k8s.io/Pod"},
				ContentType: assetpb.ContentType_RESOURCE,
			}, nil)
			if err != nil {
				t.Fatalf("ListAssets() unexpected error: %v", err)
			}

			gotMetadata := mockServer.recordedMetadata()
			if len(gotMetadata) == 0 {
				t.Fatalf("expected incoming metadata to be captured")
			}
			gotUserProjects := gotMetadata[0].Get("x-goog-user-project")
			if diff := cmp.Diff([]string{tc.wantUserProject}, gotUserProjects); diff != "" {
				t.Errorf("x-goog-user-project mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestCAIFetcher_CallOptionInjector(t *testing.T) {
	testCases := []struct {
		name            string
		injector        *googlecloud.CallOptionInjector
		wantHeaderValue string
	}{
		// Applies CallOptionInjector metadata to outgoing ListAssets RPCs.
		{
			name: "injects outgoing gRPC metadata when injector is provided",
			injector: googlecloud.NewCallOptionInjector(&metadataInjectOption{
				key:   "x-test-cai-header",
				value: "injected-value",
			}),
			wantHeaderValue: "injected-value",
		},
		// Succeeds without injecting custom metadata when CallOptionInjector is nil.
		{
			name:            "succeeds when injector is nil",
			injector:        nil,
			wantHeaderValue: "",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			mockServer := &mockCAIAssetServer{}
			factory := setupMockCAIServer(t, mockServer)
			fetcher := NewCAIFetcher(factory, tc.injector, "test-project")

			err := fetcher.ListAssets(t.Context(), CAIListAssetsRequest{
				Parent:      "projects/test-project",
				AssetTypes:  []string{"k8s.io/Pod"},
				ContentType: assetpb.ContentType_RESOURCE,
			}, nil)
			if err != nil {
				t.Fatalf("ListAssets() unexpected error: %v", err)
			}

			gotMetadata := mockServer.recordedMetadata()
			if len(gotMetadata) == 0 {
				t.Fatalf("expected incoming metadata to be captured")
			}
			values := gotMetadata[0].Get("x-test-cai-header")
			gotValue := ""
			if len(values) > 0 {
				gotValue = values[0]
			}
			if gotValue != tc.wantHeaderValue {
				t.Errorf("x-test-cai-header = %q, want %q", gotValue, tc.wantHeaderValue)
			}
		})
	}
}

func TestCAIFetcher_ContextCancellation(t *testing.T) {
	testCases := []struct {
		name             string
		preCancel        bool
		cancelOnFirst    bool
		cancelOnRPC      bool
		cancelAfterRPC   bool
		wantRequestCount int
		wantHandledCount int
	}{
		// Returns context.Canceled without sending any RPC when the context is already canceled.
		{
			name:             "returns immediately on pre-canceled context",
			preCancel:        true,
			wantRequestCount: 0,
			wantHandledCount: 0,
		},
		// Stops iterating remaining items and subsequent pages when canceled inside the callback.
		{
			name:             "stops mid-page when canceled inside handler",
			cancelOnFirst:    true,
			wantRequestCount: 1,
			wantHandledCount: 1,
		},
		// Returns context.Canceled without fetching the next page when canceled during the first RPC.
		{
			name:             "stops before next page when canceled during RPC",
			cancelOnRPC:      true,
			wantRequestCount: 1,
			wantHandledCount: 0,
		},
		// Returns context.Canceled without handing over any asset when the context is canceled while the first RPC
		// still returns its page successfully.
		{
			name:             "hands over no asset when canceled as the RPC succeeds",
			cancelAfterRPC:   true,
			wantRequestCount: 1,
			wantHandledCount: 0,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()

			mockServer := &mockCAIAssetServer{
				listPages: map[string]*assetpb.ListAssetsResponse{
					"": {
						Assets:        []*assetpb.Asset{{Name: "asset-1"}, {Name: "asset-2"}},
						NextPageToken: "page-2",
					},
					"page-2": {
						Assets: []*assetpb.Asset{{Name: "asset-3"}},
					},
				},
			}
			if tc.cancelOnRPC {
				mockServer.onListRequest = func(_ *assetpb.ListAssetsRequest) {
					cancel()
				}
			}
			if tc.preCancel {
				cancel()
			}
			var dialOptions []grpc.DialOption
			if tc.cancelAfterRPC {
				dialOptions = append(dialOptions, cancelAfterUnaryRPC(cancel))
			}

			factory := setupMockCAIServer(t, mockServer, dialOptions...)
			fetcher := NewCAIFetcher(factory, googlecloud.NewCallOptionInjector(), "test-project")

			handled := 0
			err := fetcher.ListAssets(ctx, CAIListAssetsRequest{
				Parent:      "projects/test-project",
				AssetTypes:  []string{"k8s.io/Pod"},
				ContentType: assetpb.ContentType_RESOURCE,
			}, func(_ *assetpb.Asset) {
				handled++
				if tc.cancelOnFirst {
					cancel()
				}
			})

			if !errors.Is(err, context.Canceled) {
				t.Errorf("ListAssets() error = %v, want context.Canceled", err)
			}
			if got := len(mockServer.recordedListRequests()); got != tc.wantRequestCount {
				t.Errorf("request count = %d, want %d", got, tc.wantRequestCount)
			}
			if handled != tc.wantHandledCount {
				t.Errorf("handled count = %d, want %d", handled, tc.wantHandledCount)
			}
		})
	}
}

func TestCAIFetcher_Errors(t *testing.T) {
	testCases := []struct {
		name           string
		listErr        error
		cancelAfterRPC bool
		wantCode       codes.Code
		wantSubstrs    []string
	}{
		// Wraps PermissionDenied errors with the listResource permission and cloudasset.viewer role hint.
		{
			name:        "wraps permission denied with listResource hint",
			listErr:     status.Error(codes.PermissionDenied, "permission denied"),
			wantCode:    codes.PermissionDenied,
			wantSubstrs: []string{"cloudasset.assets.listResource", "roles/cloudasset.viewer"},
		},
		// Preserves InvalidArgument status for read_time requests outside CAI's 35-day retention window.
		{
			name:        "preserves invalid argument error",
			listErr:     status.Error(codes.InvalidArgument, "Requested time must be later than UTC time"),
			wantCode:    codes.InvalidArgument,
			wantSubstrs: []string{"Requested time must be later"},
		},
		// Preserves Internal status errors returned by CAI.
		{
			name:     "preserves internal error",
			listErr:  status.Error(codes.Internal, "internal error"),
			wantCode: codes.Internal,
		},
		// Returns the PermissionDenied error with its hint instead of context.Canceled when the context is canceled
		// as the request fails, so the cancellation does not hide why the request failed.
		{
			name:           "keeps the API error when canceled as the request fails",
			listErr:        status.Error(codes.PermissionDenied, "permission denied"),
			cancelAfterRPC: true,
			wantCode:       codes.PermissionDenied,
			wantSubstrs:    []string{"cloudasset.assets.listResource", "roles/cloudasset.viewer"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var dialOptions []grpc.DialOption
			if tc.cancelAfterRPC {
				dialOptions = append(dialOptions, cancelAfterUnaryRPC(cancel))
			}
			mockServer := &mockCAIAssetServer{listErr: tc.listErr}
			factory := setupMockCAIServer(t, mockServer, dialOptions...)
			fetcher := NewCAIFetcher(factory, googlecloud.NewCallOptionInjector(), "test-project")

			err := fetcher.ListAssets(ctx, CAIListAssetsRequest{
				Parent:      "projects/test-project",
				AssetTypes:  []string{"k8s.io/Pod"},
				ContentType: assetpb.ContentType_RESOURCE,
			}, nil)
			if err == nil {
				t.Fatalf("expected error with code %v, got nil", tc.wantCode)
			}
			var s interface{ GRPCStatus() *status.Status }
			if !errors.As(err, &s) {
				t.Fatalf("expected gRPC status error, got: %v", err)
			}
			if s.GRPCStatus().Code() != tc.wantCode {
				t.Errorf("error code = %v, want %v", s.GRPCStatus().Code(), tc.wantCode)
			}
			for _, substr := range tc.wantSubstrs {
				if !strings.Contains(err.Error(), substr) {
					t.Errorf("error %q does not contain %q", err.Error(), substr)
				}
			}
		})
	}
}

func TestAssetToCAISnapshot(t *testing.T) {
	readTime := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	earlier := readTime.Add(-10 * time.Minute)
	later := readTime.Add(10 * time.Minute)

	testCases := []struct {
		name          string
		updateTime    *timestamppb.Timestamp
		readTime      time.Time
		wantStartTime time.Time
		wantNilStart  bool
	}{
		// Preserves updateTime when it precedes readTime.
		{
			name:          "preserves past updateTime",
			updateTime:    timestamppb.New(earlier),
			readTime:      readTime,
			wantStartTime: earlier,
		},
		// Preserves updateTime when it equals readTime.
		{
			name:          "preserves equal updateTime",
			updateTime:    timestamppb.New(readTime),
			readTime:      readTime,
			wantStartTime: readTime,
		},
		// Clamps a future updateTime back to readTime so IsCAIAssetActiveAt retains the snapshot.
		{
			name:          "clamps future updateTime to readTime",
			updateTime:    timestamppb.New(later),
			readTime:      readTime,
			wantStartTime: readTime,
		},
		// Populates window startTime with readTime when updateTime is nil and readTime is non-zero.
		{
			name:          "defaults nil updateTime to readTime",
			updateTime:    nil,
			readTime:      readTime,
			wantStartTime: readTime,
		},
		// Leaves window startTime nil when both updateTime and readTime are absent.
		{
			name:         "keeps nil startTime when both updateTime and readTime are zero",
			updateTime:   nil,
			readTime:     time.Time{},
			wantNilStart: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			asset := &assetpb.Asset{Name: "asset-1", UpdateTime: tc.updateTime}
			got := AssetToCAISnapshot(asset, tc.readTime)
			if got.TemporalAsset.GetAsset() != asset {
				t.Errorf("snapshot asset pointer mismatch")
			}
			if got.TemporalAsset.GetDeleted() {
				t.Errorf("snapshot Deleted = true, want false")
			}
			if tc.wantNilStart {
				if got.TemporalAsset.GetWindow().GetStartTime() != nil {
					t.Errorf("window.StartTime = %v, want nil", got.TemporalAsset.GetWindow().GetStartTime())
				}
				return
			}
			if !got.StartTime().Equal(tc.wantStartTime) {
				t.Errorf("StartTime() = %v, want %v", got.StartTime(), tc.wantStartTime)
			}
		})
	}
}

type stubCAIFetcher struct {
	assets  []*assetpb.Asset
	listErr error
	gotReqs []CAIListAssetsRequest
}

var _ CAIFetcher = (*stubCAIFetcher)(nil)

func (s *stubCAIFetcher) ListAssets(_ context.Context, req CAIListAssetsRequest, handle func(asset *assetpb.Asset)) error {
	s.gotReqs = append(s.gotReqs, req)
	if s.listErr != nil {
		return s.listErr
	}
	for _, a := range s.assets {
		if handle != nil {
			handle(a)
		}
	}
	return nil
}

func TestListCAIAssetSnapshots(t *testing.T) {
	t1 := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 12, 13, 0, 5, 0, 0, time.UTC)
	readTime := time.Date(2026, 12, 13, 0, 10, 0, 0, time.UTC)

	testCases := []struct {
		name              string
		assetTypes        []string
		assets            []*assetpb.Asset
		listErr           error
		progressLabel     string
		match             func(asset *assetpb.Asset) bool
		wantNames         []string
		wantCallCount     int
		wantIndeterminate bool
		wantMessageSubstr string
		wantErr           bool
	}{
		// Skips calling CAI when AssetTypes is empty to prevent enumerating every asset type in the project.
		{
			name:          "skips CAI call when asset types are empty",
			assetTypes:    nil,
			assets:        []*assetpb.Asset{{Name: "should-not-be-read"}},
			wantNames:     nil,
			wantCallCount: 0,
		},
		// Filters out nil and non-matching assets, sorts stably by updateTime ascending, and reports indeterminate progress.
		{
			name:          "filters, stably sorts, and reports indeterminate progress",
			assetTypes:    []string{"k8s.io/Pod"},
			progressLabel: "Listing cluster resources",
			assets: []*assetpb.Asset{
				nil,
				{Name: "keep-late", UpdateTime: timestamppb.New(t2)},
				{Name: "drop-me", UpdateTime: timestamppb.New(t1)},
				{Name: "keep-early-a", UpdateTime: timestamppb.New(t1)},
				{Name: "keep-early-b", UpdateTime: timestamppb.New(t1)},
			},
			match: func(asset *assetpb.Asset) bool {
				return strings.HasPrefix(asset.GetName(), "keep-")
			},
			wantNames:         []string{"keep-early-a", "keep-early-b", "keep-late"},
			wantCallCount:     1,
			wantIndeterminate: true,
			wantMessageSubstr: "Listing cluster resources... (4 scanned, 3 matched)",
		},
		// Accepts all non-nil assets and leaves progress untouched when match is nil and progressLabel is empty.
		{
			name:          "accepts all non-nil assets when match is nil",
			assetTypes:    []string{"k8s.io/Pod"},
			progressLabel: "",
			assets: []*assetpb.Asset{
				nil,
				{Name: "a1", UpdateTime: timestamppb.New(t1)},
				{Name: "a2", UpdateTime: timestamppb.New(t2)},
			},
			wantNames:         []string{"a1", "a2"},
			wantCallCount:     1,
			wantIndeterminate: false,
			wantMessageSubstr: "",
		},
		// Propagates errors returned by CAIFetcher.ListAssets.
		{
			name:          "propagates list error",
			assetTypes:    []string{"k8s.io/Pod"},
			listErr:       errors.New("list failed"),
			wantCallCount: 1,
			wantErr:       true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			fetcher := &stubCAIFetcher{assets: tc.assets, listErr: tc.listErr}
			progressMeta := inspectionmetadata.NewTaskProgressMetadata("test-task")
			ctx := progress.WithContext(t.Context(), progressMeta)

			got, err := ListCAIAssetSnapshots(ctx, fetcher, CAIListAssetsRequest{
				Parent:      "projects/p",
				ReadTime:    readTime,
				AssetTypes:  tc.assetTypes,
				ContentType: assetpb.ContentType_RESOURCE,
			}, tc.progressLabel, tc.match)
			if (err != nil) != tc.wantErr {
				t.Fatalf("ListCAIAssetSnapshots() error = %v, wantErr %v", err, tc.wantErr)
			}
			if len(fetcher.gotReqs) != tc.wantCallCount {
				t.Errorf("ListAssets call count = %d, want %d", len(fetcher.gotReqs), tc.wantCallCount)
			}
			if tc.wantErr {
				return
			}
			var gotNames []string
			for _, s := range got {
				gotNames = append(gotNames, s.TemporalAsset.GetAsset().GetName())
			}
			if diff := cmp.Diff(tc.wantNames, gotNames); diff != "" {
				t.Errorf("snapshot names mismatch (-want +got):\n%s", diff)
			}
			snap := progressMeta.Snapshot()
			if snap.Indeterminate != tc.wantIndeterminate {
				t.Errorf("snapshot.Indeterminate = %v, want %v", snap.Indeterminate, tc.wantIndeterminate)
			}
			if tc.wantMessageSubstr == "" {
				if snap.Message != "" {
					t.Errorf("snapshot.Message = %q, want empty", snap.Message)
				}
			} else if !strings.Contains(snap.Message, tc.wantMessageSubstr) {
				t.Errorf("snapshot.Message %q does not contain %q", snap.Message, tc.wantMessageSubstr)
			}
		})
	}
}

func TestFormatListAssetsProgress(t *testing.T) {
	testCases := []struct {
		name         string
		label        string
		scannedCount int
		matchedCount int
		elapsed      time.Duration
		want         string
	}{
		// Omits throughput rate when less than one second has elapsed.
		{
			name:         "omits rate when elapsed is less than 1 second",
			label:        "Listing cluster resources",
			scannedCount: 10,
			matchedCount: 3,
			elapsed:      500 * time.Millisecond,
			want:         "Listing cluster resources... (10 scanned, 3 matched)",
		},
		// Includes throughput rate when at least one second has elapsed and resources were scanned.
		{
			name:         "computes rate when elapsed is at least 1 second and scannedCount is positive",
			label:        "Listing cluster resources",
			scannedCount: 1000,
			matchedCount: 42,
			elapsed:      4 * time.Second,
			want:         "Listing cluster resources... (1000 scanned, 42 matched, 250.0 resources/s)",
		},
		// Omits throughput rate when no resources have been scanned yet.
		{
			name:         "omits rate when scannedCount is 0 even if elapsed is at least 1 second",
			label:        "Listing cluster resources",
			scannedCount: 0,
			matchedCount: 0,
			elapsed:      2 * time.Second,
			want:         "Listing cluster resources... (0 scanned, 0 matched)",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := formatListAssetsProgress(tc.label, tc.scannedCount, tc.matchedCount, tc.elapsed)
			if got != tc.want {
				t.Errorf("formatListAssetsProgress() = %q, want %q", got, tc.want)
			}
		})
	}
}
