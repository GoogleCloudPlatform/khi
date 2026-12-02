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

package apiv1

import (
	"context"
	"errors"
	"log/slog"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud/accesstoken"
	apiv1 "github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1"
	"github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1/apiv1connect"
)

var _ apiv1connect.AccessTokenServiceHandler = (*AccessTokenServiceServer)(nil)

// AccessTokenServiceServer implements apiv1connect.AccessTokenServiceHandler for managing runtime Google Cloud access token overrides.
type AccessTokenServiceServer struct {
	store        *accesstoken.Store
	oauthEnabled bool
}

// NewAccessTokenServiceServer creates a new AccessTokenServiceServer backed by store.
func NewAccessTokenServiceServer(store *accesstoken.Store, oauthEnabled bool) *AccessTokenServiceServer {
	return &AccessTokenServiceServer{
		store:        store,
		oauthEnabled: oauthEnabled,
	}
}

// UpdateAccessToken validates and stores a runtime OAuth2 access token override without logging raw token values.
func (s *AccessTokenServiceServer) UpdateAccessToken(
	ctx context.Context,
	req *connect.Request[apiv1.UpdateAccessTokenRequest],
) (*connect.Response[apiv1.UpdateAccessTokenResponse], error) {
	if err := s.store.Update(req.Msg.GetAccessToken()); err != nil {
		if errors.Is(err, accesstoken.ErrInvalidAccessToken) {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	slog.InfoContext(ctx, "Updated runtime Google Cloud access token override")
	return connect.NewResponse(&apiv1.UpdateAccessTokenResponse{}), nil
}

// ClearAccessToken removes any active runtime access token override so KHI reverts to its configured default credential source.
func (s *AccessTokenServiceServer) ClearAccessToken(
	ctx context.Context,
	_ *connect.Request[apiv1.ClearAccessTokenRequest],
) (*connect.Response[apiv1.ClearAccessTokenResponse], error) {
	s.store.Clear()
	slog.InfoContext(ctx, "Cleared runtime Google Cloud access token override")
	return connect.NewResponse(&apiv1.ClearAccessTokenResponse{}), nil
}

// GetAccessTokenStatus returns non-secret metadata describing the active and default credential sources.
func (s *AccessTokenServiceServer) GetAccessTokenStatus(
	_ context.Context,
	_ *connect.Request[apiv1.GetAccessTokenStatusRequest],
) (*connect.Response[apiv1.GetAccessTokenStatusResponse], error) {
	status := s.store.Status()
	defaultSource := apiv1.AccessTokenSource_ACCESS_TOKEN_SOURCE_ADC
	if s.oauthEnabled {
		defaultSource = apiv1.AccessTokenSource_ACCESS_TOKEN_SOURCE_OAUTH
	}
	activeSource := defaultSource
	var updatedAt *timestamppb.Timestamp
	if status.Overridden {
		activeSource = apiv1.AccessTokenSource_ACCESS_TOKEN_SOURCE_OVERRIDE
		if !status.UpdatedAt.IsZero() {
			updatedAt = timestamppb.New(status.UpdatedAt)
		}
	}

	return connect.NewResponse(&apiv1.GetAccessTokenStatusResponse{
		IsOverridden:  proto.Bool(status.Overridden),
		ActiveSource:  activeSource.Enum(),
		DefaultSource: defaultSource.Enum(),
		UpdatedAt:     updatedAt,
	}), nil
}
