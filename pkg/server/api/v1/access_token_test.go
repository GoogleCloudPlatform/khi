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
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/go-cmp/cmp"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/testing/protocmp"

	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud/accesstoken"
	apiv1 "github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1"
	"github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1/apiv1connect"
)

// TestAccessTokenServiceServer_UpdateAccessToken_Valid verifies valid updates and outer whitespace trimming.
func TestAccessTokenServiceServer_UpdateAccessToken_Valid(t *testing.T) {
	testCases := []struct {
		name      string
		rawToken  string
		wantToken string
	}{
		// Accepts a valid token and stores it in the underlying store.
		{
			name:      "valid token",
			rawToken:  "ya29.valid-token",
			wantToken: "ya29.valid-token",
		},
		// Trims outer whitespace and trailing newline from gcloud output.
		{
			name:      "trimmed token with trailing newline",
			rawToken:  "  ya29.trimmed-token\n",
			wantToken: "ya29.trimmed-token",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			store := accesstoken.NewStore()
			svc := NewAccessTokenServiceServer(store, false)

			resp, err := svc.UpdateAccessToken(t.Context(), connect.NewRequest(&apiv1.UpdateAccessTokenRequest{
				AccessToken: proto.String(tc.rawToken),
			}))

			if err != nil {
				t.Fatalf("UpdateAccessToken() unexpected error: %v", err)
			}
			if resp == nil || resp.Msg == nil {
				t.Fatal("UpdateAccessToken() returned nil response")
			}
			tok, overridden, _ := store.Snapshot()
			if !overridden || tok.AccessToken != tc.wantToken {
				t.Errorf("store.Snapshot() = (%v, %v), want token %q", tok, overridden, tc.wantToken)
			}
		})
	}
}

// TestAccessTokenServiceServer_UpdateAccessToken_Invalid verifies that malformed tokens return InvalidArgument without mutating store state or echoing secrets.
func TestAccessTokenServiceServer_UpdateAccessToken_Invalid(t *testing.T) {
	testCases := []struct {
		name     string
		rawToken string
	}{
		// Rejects an empty token with InvalidArgument.
		{
			name:     "empty token returns invalid argument",
			rawToken: "",
		},
		// Rejects a token containing embedded whitespace without echoing the secret in the error message.
		{
			name:     "token with internal space returns invalid argument without leaking secret",
			rawToken: "secret-abc secret-def",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			store := accesstoken.NewStore()
			svc := NewAccessTokenServiceServer(store, false)

			_, err := svc.UpdateAccessToken(t.Context(), connect.NewRequest(&apiv1.UpdateAccessTokenRequest{
				AccessToken: proto.String(tc.rawToken),
			}))

			if gotCode := connect.CodeOf(err); gotCode != connect.CodeInvalidArgument {
				t.Fatalf("connect.CodeOf(err) = %v (err=%v), want %v", gotCode, err, connect.CodeInvalidArgument)
			}
			if trimmed := strings.TrimSpace(tc.rawToken); trimmed != "" && strings.Contains(err.Error(), trimmed) {
				t.Errorf("UpdateAccessToken() error leaked raw token: %q", err.Error())
			}
			if store.Status().Overridden {
				t.Error("store.Status().Overridden = true after failed update, want false")
			}
		})
	}
}

// TestAccessTokenServiceServer_GetAccessTokenStatusAndClear verifies non-secret status reporting across ADC, OAuth, overridden, and cleared states.
func TestAccessTokenServiceServer_GetAccessTokenStatusAndClear(t *testing.T) {
	testCases := []struct {
		name           string
		oauthEnabled   bool
		setTokenBefore string
		clearBeforeGet bool
		want           *apiv1.GetAccessTokenStatusResponse
		wantUpdatedAt  bool
	}{
		// Reports ADC as both default and active source when not overridden and OAuth is disabled.
		{
			name:         "adc default without override",
			oauthEnabled: false,
			want: &apiv1.GetAccessTokenStatusResponse{
				IsOverridden:  proto.Bool(false),
				ActiveSource:  apiv1.AccessTokenSource_ACCESS_TOKEN_SOURCE_ADC.Enum(),
				DefaultSource: apiv1.AccessTokenSource_ACCESS_TOKEN_SOURCE_ADC.Enum(),
			},
			wantUpdatedAt: false,
		},
		// Reports OAuth as both default and active source when not overridden and OAuth is enabled.
		{
			name:         "oauth default without override",
			oauthEnabled: true,
			want: &apiv1.GetAccessTokenStatusResponse{
				IsOverridden:  proto.Bool(false),
				ActiveSource:  apiv1.AccessTokenSource_ACCESS_TOKEN_SOURCE_OAUTH.Enum(),
				DefaultSource: apiv1.AccessTokenSource_ACCESS_TOKEN_SOURCE_OAUTH.Enum(),
			},
			wantUpdatedAt: false,
		},
		// Reports OVERRIDE as active source with updated_at while preserving ADC default source.
		{
			name:           "adc default with active override",
			oauthEnabled:   false,
			setTokenBefore: "ya29.override-adc",
			want: &apiv1.GetAccessTokenStatusResponse{
				IsOverridden:  proto.Bool(true),
				ActiveSource:  apiv1.AccessTokenSource_ACCESS_TOKEN_SOURCE_OVERRIDE.Enum(),
				DefaultSource: apiv1.AccessTokenSource_ACCESS_TOKEN_SOURCE_ADC.Enum(),
			},
			wantUpdatedAt: true,
		},
		// Reports OVERRIDE as active source with updated_at while preserving OAuth default source.
		{
			name:           "oauth default with active override",
			oauthEnabled:   true,
			setTokenBefore: "ya29.override-oauth",
			want: &apiv1.GetAccessTokenStatusResponse{
				IsOverridden:  proto.Bool(true),
				ActiveSource:  apiv1.AccessTokenSource_ACCESS_TOKEN_SOURCE_OVERRIDE.Enum(),
				DefaultSource: apiv1.AccessTokenSource_ACCESS_TOKEN_SOURCE_OAUTH.Enum(),
			},
			wantUpdatedAt: true,
		},
		// Reverts to OAuth and clears updated_at after ClearAccessToken is called.
		{
			name:           "oauth default after clear",
			oauthEnabled:   true,
			setTokenBefore: "ya29.override-cleared",
			clearBeforeGet: true,
			want: &apiv1.GetAccessTokenStatusResponse{
				IsOverridden:  proto.Bool(false),
				ActiveSource:  apiv1.AccessTokenSource_ACCESS_TOKEN_SOURCE_OAUTH.Enum(),
				DefaultSource: apiv1.AccessTokenSource_ACCESS_TOKEN_SOURCE_OAUTH.Enum(),
			},
			wantUpdatedAt: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			store := accesstoken.NewStore()
			svc := NewAccessTokenServiceServer(store, tc.oauthEnabled)
			if tc.setTokenBefore != "" {
				if _, err := svc.UpdateAccessToken(t.Context(), connect.NewRequest(&apiv1.UpdateAccessTokenRequest{
					AccessToken: proto.String(tc.setTokenBefore),
				})); err != nil {
					t.Fatalf("UpdateAccessToken() unexpected error: %v", err)
				}
			}
			if tc.clearBeforeGet {
				if _, err := svc.ClearAccessToken(t.Context(), connect.NewRequest(&apiv1.ClearAccessTokenRequest{})); err != nil {
					t.Fatalf("ClearAccessToken() unexpected error: %v", err)
				}
			}

			resp, err := svc.GetAccessTokenStatus(t.Context(), connect.NewRequest(&apiv1.GetAccessTokenStatusRequest{}))

			if err != nil {
				t.Fatalf("GetAccessTokenStatus() unexpected error: %v", err)
			}
			gotHasUpdatedAt := resp.Msg.GetUpdatedAt() != nil
			if gotHasUpdatedAt != tc.wantUpdatedAt {
				t.Errorf("GetUpdatedAt() != nil is %v, want %v", gotHasUpdatedAt, tc.wantUpdatedAt)
			}
			if diff := cmp.Diff(
				tc.want,
				resp.Msg,
				protocmp.Transform(),
				protocmp.IgnoreFields(&apiv1.GetAccessTokenStatusResponse{}, "updated_at"),
			); diff != "" {
				t.Errorf("GetAccessTokenStatus() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestAccessTokenServiceServer_ConnectJSONRoundTrip verifies that curl-style JSON POST requests work over the Connect HTTP handler without echoing secrets.
func TestAccessTokenServiceServer_ConnectJSONRoundTrip(t *testing.T) {
	store := accesstoken.NewStore()
	_, handler := apiv1connect.NewAccessTokenServiceHandler(NewAccessTokenServiceServer(store, false))

	const secretToken = "ya29.super-secret-json-token"

	updateRec := httptest.NewRecorder()
	updateReq := httptest.NewRequest(
		http.MethodPost,
		apiv1connect.AccessTokenServiceUpdateAccessTokenProcedure,
		bytes.NewBufferString(`{"accessToken":"`+secretToken+`\n"}`),
	)
	updateReq.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(updateRec, updateReq)

	if updateRec.Code != http.StatusOK {
		t.Fatalf("UpdateAccessToken HTTP status = %d, want %d (body: %s)", updateRec.Code, http.StatusOK, updateRec.Body.String())
	}
	if strings.Contains(updateRec.Body.String(), secretToken) {
		t.Errorf("UpdateAccessToken response body leaked secret token")
	}

	statusRec := httptest.NewRecorder()
	statusReq := httptest.NewRequest(
		http.MethodPost,
		apiv1connect.AccessTokenServiceGetAccessTokenStatusProcedure,
		bytes.NewBufferString(`{}`),
	)
	statusReq.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(statusRec, statusReq)

	if statusRec.Code != http.StatusOK {
		t.Fatalf("GetAccessTokenStatus HTTP status = %d, want %d (body: %s)", statusRec.Code, http.StatusOK, statusRec.Body.String())
	}
	if strings.Contains(statusRec.Body.String(), secretToken) {
		t.Errorf("GetAccessTokenStatus response body leaked secret token")
	}
	var gotStatus map[string]any
	if err := json.Unmarshal(statusRec.Body.Bytes(), &gotStatus); err != nil {
		t.Fatalf("json.Unmarshal(status) failed: %v", err)
	}
	if gotStatus["isOverridden"] != true || gotStatus["activeSource"] != "ACCESS_TOKEN_SOURCE_OVERRIDE" || gotStatus["defaultSource"] != "ACCESS_TOKEN_SOURCE_ADC" {
		t.Errorf("unexpected status JSON: %v", gotStatus)
	}
	if _, hasUpdatedAt := gotStatus["updatedAt"]; !hasUpdatedAt {
		t.Errorf("expected updatedAt in status JSON: %v", gotStatus)
	}

	clearRec := httptest.NewRecorder()
	clearReq := httptest.NewRequest(
		http.MethodPost,
		apiv1connect.AccessTokenServiceClearAccessTokenProcedure,
		bytes.NewBufferString(`{}`),
	)
	clearReq.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(clearRec, clearReq)

	if clearRec.Code != http.StatusOK {
		t.Fatalf("ClearAccessToken HTTP status = %d, want %d", clearRec.Code, http.StatusOK)
	}
	if store.Status().Overridden {
		t.Error("store.Status().Overridden = true after ClearAccessToken, want false")
	}
}
