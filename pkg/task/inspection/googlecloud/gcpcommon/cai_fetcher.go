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
	"slices"
	"time"

	assetpb "cloud.google.com/go/asset/apiv1/assetpb"
	"google.golang.org/api/iterator"
	"google.golang.org/api/option"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud"
	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/progress"
	"github.com/GoogleCloudPlatform/khi/pkg/parameters"
)

// MaxCAIListAssetsPageSize is the maximum page size accepted by Cloud Asset Inventory ListAssets requests.
const MaxCAIListAssetsPageSize = 1000

var _ CAIFetcher = (*caiFetcher)(nil)

// CAIListAssetsRequest specifies parameters for streaming assets from Cloud Asset Inventory at a point in time.
type CAIListAssetsRequest struct {
	// Parent is the CAI parent scope, such as "projects/my-project".
	Parent string
	// ReadTime is the snapshot timestamp passed to ListAssets.
	ReadTime time.Time
	// AssetTypes restricts the response to the specified CAI asset types.
	AssetTypes []string
	// ContentType selects the asset payload detail returned by ListAssets.
	ContentType assetpb.ContentType
}

// CAIFetcher defines operations to query Google Cloud Asset Inventory.
type CAIFetcher interface {
	// ListAssets streams assets matching req and invokes handle for each yielded asset.
	ListAssets(ctx context.Context, req CAIListAssetsRequest, handle func(asset *assetpb.Asset)) error
}

// caiFetcher implements CAIFetcher to query Google Cloud Asset Inventory.
type caiFetcher struct {
	factory            *googlecloud.ClientFactory
	callOptionInjector *googlecloud.CallOptionInjector
	defaultProjectID   string
}

// NewCAIFetcher creates a new CAIFetcher with the given client factory and call option injector.
func NewCAIFetcher(factory *googlecloud.ClientFactory, callOptionInjector *googlecloud.CallOptionInjector, defaultProjectID string) CAIFetcher {
	return &caiFetcher{
		factory:            factory,
		callOptionInjector: callOptionInjector,
		defaultProjectID:   defaultProjectID,
	}
}

// AssetToCAISnapshot wraps an Asset returned at readTime in a CAIAssetSnapshot compatible with TemporalAsset pipelines.
// Missing or future update timestamps are clamped to readTime when readTime is non-zero so IsCAIAssetActiveAt retains the snapshot.
func AssetToCAISnapshot(asset *assetpb.Asset, readTime time.Time) *CAIAssetSnapshot {
	observed := asset.GetUpdateTime()
	if !readTime.IsZero() && (observed == nil || observed.AsTime().After(readTime)) {
		observed = timestamppb.New(readTime)
	}
	return &CAIAssetSnapshot{
		TemporalAsset: &assetpb.TemporalAsset{
			Asset:   asset,
			Window:  &assetpb.TimeWindow{StartTime: observed},
			Deleted: false,
		},
	}
}

// ListCAIAssetSnapshots streams assets from CAI matching req, retains non-nil assets accepted by match,
// and returns them wrapped as CAIAssetSnapshot entries sorted stably by start time ascending.
// Passing an empty AssetTypes slice returns an empty slice without querying CAI because ListAssets would otherwise enumerate every asset type in the parent.
func ListCAIAssetSnapshots(
	ctx context.Context,
	fetcher CAIFetcher,
	req CAIListAssetsRequest,
	progressLabel string,
	match func(asset *assetpb.Asset) bool,
) ([]*CAIAssetSnapshot, error) {
	if len(req.AssetTypes) == 0 {
		return []*CAIAssetSnapshot{}, nil
	}

	startTime := time.Now()
	scanned := 0
	matched := 0
	reportProgress := func() {
		if progressLabel == "" {
			return
		}
		progress.ReportIndeterminate(ctx, formatListAssetsProgress(progressLabel, scanned, matched, time.Since(startTime)))
	}
	reportProgress()

	snapshots := []*CAIAssetSnapshot{}
	err := fetcher.ListAssets(ctx, req, func(asset *assetpb.Asset) {
		if asset == nil {
			return
		}
		scanned++
		if match == nil || match(asset) {
			matched++
			snapshots = append(snapshots, AssetToCAISnapshot(asset, req.ReadTime))
		}
		reportProgress()
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list assets from CAI: %w", err)
	}

	slices.SortStableFunc(snapshots, func(a, b *CAIAssetSnapshot) int {
		return a.StartTime().Compare(b.StartTime())
	})
	return snapshots, nil
}

// ListAssets streams assets matching req and invokes handle for each yielded asset.
// It stops invoking handle and returns the context error once ctx is canceled, unless the API reported an error at
// the same time, in which case that error is returned.
func (f *caiFetcher) ListAssets(ctx context.Context, req CAIListAssetsRequest, handle func(asset *assetpb.Asset)) error {
	container := f.resourceContainer()
	callCtx := ctx
	if f.callOptionInjector != nil {
		callCtx = f.callOptionInjector.InjectToCallContext(ctx, container)
	}
	if err := callCtx.Err(); err != nil {
		return err
	}

	client, err := f.factory.AssetClient(callCtx, container, f.clientOptions()...)
	if err != nil {
		return fmt.Errorf("failed to create asset client: %w", err)
	}

	pbReq := &assetpb.ListAssetsRequest{
		Parent:      req.Parent,
		AssetTypes:  req.AssetTypes,
		ContentType: req.ContentType,
		PageSize:    MaxCAIListAssetsPageSize,
	}
	if !req.ReadTime.IsZero() {
		pbReq.ReadTime = timestamppb.New(req.ReadTime)
	}

	it := client.ListAssets(callCtx, pbReq)
	for {
		if err := callCtx.Err(); err != nil {
			return err
		}
		res, err := it.Next()
		if errors.Is(err, iterator.Done) {
			break
		}
		if err != nil {
			return listAssetsPageError(callCtx, err, req.Parent)
		}
		// A page request that races with the cancellation can still return its page, and its assets must not reach
		// the handler.
		if ctxErr := callCtx.Err(); ctxErr != nil {
			return ctxErr
		}
		if handle != nil {
			handle(res)
		}
	}
	return nil
}

// resolveQuotaProjectID determines the quota project to use, prioritizing parameters.Auth.QuotaProjectID.
func (f *caiFetcher) resolveQuotaProjectID() string {
	if parameters.Auth.QuotaProjectID != nil && *parameters.Auth.QuotaProjectID != "" {
		return *parameters.Auth.QuotaProjectID
	}
	return f.defaultProjectID
}

// clientOptions generates the client options for CAI API, including quota project settings.
func (f *caiFetcher) clientOptions() []option.ClientOption {
	quotaProject := f.resolveQuotaProjectID()
	if quotaProject != "" {
		return []option.ClientOption{option.WithQuotaProject(quotaProject)}
	}
	return nil
}

// resourceContainer returns a ResourceContainer representing the project for the call.
func (f *caiFetcher) resourceContainer() googlecloud.ResourceContainer {
	return googlecloud.Project(f.defaultProjectID)
}

// listAssetsPageError converts the error of a failed ListAssets page request into the error ListAssets returns.
// It returns the context error only when the request failed with the status of that context error, which is how a
// request aborted by the context surfaces. Any other error is kept, so a cancellation that happens at the same time
// never hides the error reported by the API.
func listAssetsPageError(ctx context.Context, pageErr error, parent string) error {
	if ctxErr := ctx.Err(); ctxErr != nil && status.Code(pageErr) == status.FromContextError(ctxErr).Code() {
		return ctxErr
	}
	return fmt.Errorf("error iterating listed assets: %w", googlecloud.WrapPermissionDenied(pageErr, parent, "cloudasset.assets.listResource"))
}

// formatListAssetsProgress formats an indeterminate progress message for a CAI ListAssets scan.
func formatListAssetsProgress(label string, scannedCount, matchedCount int, elapsed time.Duration) string {
	if elapsed >= time.Second && scannedCount > 0 {
		rate := float64(scannedCount) / elapsed.Seconds()
		return fmt.Sprintf("%s... (%d scanned, %d matched, %.1f resources/s)", label, scannedCount, matchedCount, rate)
	}
	return fmt.Sprintf("%s... (%d scanned, %d matched)", label, scannedCount, matchedCount)
}
