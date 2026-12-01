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

package streamingutil

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"
)

// SnapshotProvider returns the current state snapshot.
type SnapshotProvider[T any] func(ctx context.Context) (T, error)

// SubscriptionProvider returns a channel for real-time events and a cleanup function.
type SubscriptionProvider[T any] func(ctx context.Context) (<-chan T, func())

type watchParams[T any, Resp any] struct {
	cycleDuration time.Duration
	pollInterval  time.Duration
	snapshot      SnapshotProvider[T]
	subscribe     SubscriptionProvider[T]
	mapResponse   func(T) (*Resp, bool)
	send          func(*Resp) error
}

// StreamWatch executes a standard stream cycle (up to cycleDuration).
// It streams updates from either a subscription channel or periodic polling, returning CodeInvalidArgument if subscribe is nil and pollInterval is not positive.
func StreamWatch[T any, Resp any](
	ctx context.Context,
	stream *connect.ServerStream[Resp],
	cycleDuration time.Duration,
	pollInterval time.Duration,
	snapshot SnapshotProvider[T],
	subscribe SubscriptionProvider[T],
	mapResponse func(T) (*Resp, bool),
) error {
	return streamWatchWith(ctx, watchParams[T, Resp]{
		cycleDuration: cycleDuration,
		pollInterval:  pollInterval,
		snapshot:      snapshot,
		subscribe:     subscribe,
		mapResponse:   mapResponse,
		send: func(resp *Resp) error {
			return stream.Send(resp)
		},
	})
}

// PollSnapshot resolves the current snapshot and constructs a Unary connect.Response.
func PollSnapshot[T any, Resp any](
	ctx context.Context,
	snapshot SnapshotProvider[T],
	mapResponse func(T) *Resp,
) (*connect.Response[Resp], error) {
	item, err := snapshot(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(mapResponse(item)), nil
}

func streamWatchWith[T any, Resp any](ctx context.Context, params watchParams[T, Resp]) error {
	if params.subscribe == nil && params.pollInterval <= 0 {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("pollInterval must be positive when subscribe is nil"))
	}

	initial, err := params.snapshot(ctx)
	if err != nil {
		return connect.NewError(connect.CodeInternal, err)
	}
	if err := sendMappedResponse(initial, params.mapResponse, params.send); err != nil {
		return err
	}

	timer := time.NewTimer(params.cycleDuration)
	defer timer.Stop()

	if params.subscribe != nil {
		return watchSubscription(ctx, timer.C, params)
	}
	return watchPolling(ctx, timer.C, params)
}

func watchSubscription[T any, Resp any](
	ctx context.Context,
	cycleDone <-chan time.Time,
	params watchParams[T, Resp],
) error {
	eventCh, unsubscribe := params.subscribe(ctx)
	if unsubscribe != nil {
		defer unsubscribe()
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-cycleDone:
			return nil
		case event, ok := <-eventCh:
			if !ok {
				return nil
			}
			if err := sendMappedResponse(event, params.mapResponse, params.send); err != nil {
				return err
			}
		}
	}
}

func watchPolling[T any, Resp any](
	ctx context.Context,
	cycleDone <-chan time.Time,
	params watchParams[T, Resp],
) error {
	ticker := time.NewTicker(params.pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-cycleDone:
			return nil
		case <-ticker.C:
			item, err := params.snapshot(ctx)
			if err != nil {
				return connect.NewError(connect.CodeInternal, err)
			}
			if err := sendMappedResponse(item, params.mapResponse, params.send); err != nil {
				return err
			}
		}
	}
}

func sendMappedResponse[T any, Resp any](
	item T,
	mapResponse func(T) (*Resp, bool),
	send func(*Resp) error,
) error {
	resp, ok := mapResponse(item)
	if !ok || resp == nil {
		return nil
	}
	return send(resp)
}
