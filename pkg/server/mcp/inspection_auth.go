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

package mcp

import (
	"errors"
	"net/http"
	"strings"

	"cloud.google.com/go/auth"
	"github.com/googleapis/gax-go/v2/apierror"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud/oauth"
)

type googleCloudAuthErrorData struct {
	RetryTool               string
	AccessTokenEndpointPath string
}

// googleCloudAuthErrorResult renders the GOOGLE_CLOUD_AUTH error guidance with local ADC and remote AccessTokenService instructions.
func (h *InspectionHandler) googleCloudAuthErrorResult(retryTool string) (*mcpsdk.CallToolResult, any, error) {
	return h.templates.ErrorToolResult("google_cloud_auth_error.md.tmpl", googleCloudAuthErrorData{
		RetryTool:               retryTool,
		AccessTokenEndpointPath: h.accessTokenEndpointPath,
	})
}

// isGoogleCloudAuthError checks if the given error is caused by missing, expired, or rejected Google Cloud credentials.
func isGoogleCloudAuthError(err error) bool {
	// gRPC clients turn token failures into this status and flatten the token error into its message.
	// Servers also return it for rejected tokens. status.Code walks wrapped errors.
	if status.Code(err) == codes.Unauthenticated {
		return true
	}
	// Interactive OAuth waits that time out indicate credentials were never supplied.
	if errors.Is(err, oauth.ErrAuthTimeout) {
		return true
	}
	// REST clients keep the token error from cloud.google.com/go/auth in the chain.
	// Only 4xx responses from the token endpoint mean the credentials themselves were rejected.
	var tokenErr *auth.Error
	if errors.As(err, &tokenErr) && tokenErr.Response != nil &&
		tokenErr.Response.StatusCode >= http.StatusBadRequest && tokenErr.Response.StatusCode < http.StatusInternalServerError {
		return true
	}
	// GAPIC REST clients wrap HTTP 401 responses (such as expired override access tokens) in *apierror.APIError.
	var apiErr *apierror.APIError
	if errors.As(err, &apiErr) && apiErr.HTTPCode() == http.StatusUnauthorized {
		return true
	}
	if parsed, ok := apierror.ParseError(err, false); ok && parsed.HTTPCode() == http.StatusUnauthorized {
		return true
	}
	// credentials.DetectDefault reports missing Application Default Credentials only as a formatted error
	// without a type or sentinel, so this case can only be detected by its message.
	return strings.Contains(err.Error(), "could not find default credentials")
}
