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
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"cloud.google.com/go/auth"
	"github.com/googleapis/gax-go/v2/apierror"
	"google.golang.org/api/googleapi"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud/oauth"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/core/task/taskid"
)

// TestIsGoogleCloudAuthError verifies classification of gRPC, REST, ADC, and OAuth credential failures.
func TestIsGoogleCloudAuthError(t *testing.T) {
	taskErr := func(err error) error {
		return &coretask.TaskError{TaskID: taskid.NewDefaultImplementationID[any]("query-task"), Err: err}
	}
	tokenErr := func(statusCode int) error {
		return &url.Error{Op: "Post", URL: "https://oauth2.googleapis.com/token", Err: &auth.Error{
			Response: &http.Response{StatusCode: statusCode},
			Body:     []byte(`{"error":"invalid_grant"}`),
		}}
	}
	wrappedAPI401, ok := apierror.FromError(&googleapi.Error{Code: http.StatusUnauthorized, Message: "invalid credentials"})
	if !ok {
		t.Fatal("apierror.FromError() failed to construct 401 *apierror.APIError")
	}
	testCases := []struct {
		name string
		err  error
		want bool
	}{
		// Recognizes gRPC Unauthenticated status emitted on failed per-RPC credentials.
		{
			name: "gRPC unauthenticated status from a failed token fetch",
			err:  taskErr(status.Error(codes.Unauthenticated, "transport: per-RPC creds failed due to error: auth: cannot fetch token: 400")),
			want: true,
		},
		// Recognizes REST token endpoint 4xx errors from cloud.google.com/go/auth.
		{
			name: "REST token error with a 4xx response",
			err:  taskErr(fmt.Errorf("failed to list regions: %w", tokenErr(http.StatusBadRequest))),
			want: true,
		},
		// Ignores 500 Internal Server Error responses from the token endpoint at the 4xx/5xx boundary.
		{
			name: "REST token error with a 500 response",
			err:  taskErr(tokenErr(http.StatusInternalServerError)),
			want: false,
		},
		// Ignores transient 5xx responses from the token endpoint.
		{
			name: "REST token error with a 5xx response",
			err:  taskErr(tokenErr(http.StatusServiceUnavailable)),
			want: false,
		},
		// Recognizes missing Application Default Credentials error messages.
		{
			name: "default credentials missing",
			err:  taskErr(fmt.Errorf("credentials: could not find default credentials. See https://cloud.google.com/docs/authentication/external/set-up-adc for more information")),
			want: true,
		},
		// Recognizes HTTP 401 Unauthorized returned as *googleapi.Error when an override access token expires.
		{
			name: "REST googleapi 401 unauthorized",
			err:  taskErr(&googleapi.Error{Code: http.StatusUnauthorized, Message: "Request had invalid authentication credentials."}),
			want: true,
		},
		// Recognizes HTTP 401 Unauthorized wrapped directly as *apierror.APIError by GAPIC REST clients.
		{
			name: "REST apierror 401 unauthorized",
			err:  taskErr(fmt.Errorf("list regions failed: %w", wrappedAPI401)),
			want: true,
		},
		// Recognizes interactive OAuth popup timeouts as Google Cloud auth errors.
		{
			name: "interactive oauth timeout",
			err:  taskErr(fmt.Errorf("oauth failed: %w", oauth.ErrAuthTimeout)),
			want: true,
		},
		// Does not treat IAM PermissionDenied as a credential auth error.
		{
			name: "gRPC permission denied status",
			err:  taskErr(status.Error(codes.PermissionDenied, "logging.logEntries.list denied")),
			want: false,
		},
		// Does not match untyped errors that are not ADC missing messages.
		{
			name: "untyped non-ADC error message",
			err:  taskErr(errors.New("oauth2: cannot fetch token: 400 Bad Request invalid_grant")),
			want: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := isGoogleCloudAuthError(tc.err)
			if got != tc.want {
				t.Errorf("isGoogleCloudAuthError(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

// TestInspectionHandler_GoogleCloudAuthError_CustomBasePath verifies that GOOGLE_CLOUD_AUTH guidance prefixes the AccessTokenService endpoint with the configured basePath.
func TestInspectionHandler_GoogleCloudAuthError_CustomBasePath(t *testing.T) {
	handler := NewInspectionHandler(nil, nil, "/khi/")

	res, _, err := handler.googleCloudAuthErrorResult("dry_run_inspection")

	if err != nil {
		t.Fatalf("googleCloudAuthErrorResult() unexpected error: %v", err)
	}
	wantEndpoint := "/khi/api.v1.AccessTokenService/UpdateAccessToken"
	if res == nil || !res.IsError || len(res.Content) != 1 {
		t.Fatalf("unexpected error tool result: %+v", res)
	}
	gotText := fmt.Sprint(res.Content[0])
	if !strings.Contains(gotText, wantEndpoint) {
		t.Errorf("error guidance missing custom basePath endpoint %q:\n%s", wantEndpoint, gotText)
	}
}
