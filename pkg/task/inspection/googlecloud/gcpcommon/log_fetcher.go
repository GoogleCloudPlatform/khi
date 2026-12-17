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

package gcpcommon

import (
	"context"
	"errors"
	"strings"
	"time"

	"cloud.google.com/go/logging/apiv2/loggingpb"
	"github.com/googleapis/gax-go/v2"
	"google.golang.org/api/iterator"
	"google.golang.org/grpc/codes"

	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud"
)

// LogFetcher is an interface for fetching logs from Cloud Logging with a given filter
// and sending them to a specified channel.
// The implementation must close the destination channel after the query is done.
type LogFetcher interface {
	// FetchLogs queries Cloud Logging with the given filter and streams matching entries to dest.
	FetchLogs(dest chan<- *loggingpb.LogEntry, ctx context.Context, filter string, container googlecloud.ResourceContainer, resourceContainers []string) error
}

// logFetcherImpl is the implementation of LogFetcher actually accessing to the Cloud Logging API.
type logFetcherImpl struct {
	factory            *googlecloud.ClientFactory
	callOptionInjector *googlecloud.CallOptionInjector
	pageSize           int32
	orderBy            string
}

// NewLogFetcher returns the instance of LogFetcher initialized with the given *googlecloud.ClientFactory.
func NewLogFetcher(clientFactory *googlecloud.ClientFactory, callOptionInjector *googlecloud.CallOptionInjector, pageSize int32) LogFetcher {
	return &logFetcherImpl{
		factory:            clientFactory,
		pageSize:           pageSize,
		orderBy:            "timestamp asc",
		callOptionInjector: callOptionInjector,
	}
}

// FetchLogs implements LogFetcher.
// It returns the context error once ctx is canceled, unless Cloud Logging reported an error at the same time, in
// which case that error is returned.
func (l *logFetcherImpl) FetchLogs(dest chan<- *loggingpb.LogEntry, ctx context.Context, filter string, container googlecloud.ResourceContainer, resourceContainers []string) error {
	defer close(dest)
	client, err := l.factory.LoggingClient(ctx, container)
	if err != nil {
		return err
	}

	ctx = l.callOptionInjector.InjectToCallContext(ctx, container)
	iter := client.ListLogEntries(ctx, &loggingpb.ListLogEntriesRequest{
		ResourceNames: resourceContainers,
		Filter:        filter,
		OrderBy:       l.orderBy,
		PageSize:      l.pageSize,
	}, gax.WithRetry(func() gax.Retryer {
		return newCloudLoggingRetrier(ctx)
	}), googlecloud.NeverTimeout)

	for {
		entry, err := iter.Next()
		if errors.Is(err, iterator.Done) {
			break
		}
		if err != nil {
			defaultResource, defaultPermission := defaultLogPermissionTarget(container, resourceContainers)
			return failedCallError(ctx, err, googlecloud.WrapPermissionDenied(err, defaultResource, defaultPermission))
		}

		// A request that races with the cancellation can still return its entries, and they must not reach dest.
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		select {
		case dest <- entry:
		case <-ctx.Done():
			return ctx.Err()
		}

	}
	return nil
}

func defaultLogPermissionTarget(container googlecloud.ResourceContainer, resourceContainers []string) (string, string) {
	defaultResource := container.Identifier()
	defaultPermission := "logging.logEntries.list"
	if len(resourceContainers) == 1 && resourceContainers[0] != "" {
		defaultResource = resourceContainers[0]
		if strings.Contains(defaultResource, "/views/") {
			defaultPermission = "logging.views.access"
		}
	}
	return defaultResource, defaultPermission
}

func newCloudLoggingRetrier(ctx context.Context) gax.Retryer {
	// Cloud Logging may return PermissionError even when caller has sufficient permission especially when the project contains many log views.
	// Allow up to 5 Permission errors in series.
	return googlecloud.NewRetryWithCountBudget([]codes.Code{
		codes.PermissionDenied,
	}, 100*time.Millisecond, 1.0, time.Second, 5, googlecloud.NewDefaultRetryerWithContext(ctx),
	)
}
