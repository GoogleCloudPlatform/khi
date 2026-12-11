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

package parameters

import (
	"flag"
	"os"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"

	"github.com/GoogleCloudPlatform/khi/pkg/testutil"
)

func TestAuthParameters(t *testing.T) {
	testCases := []struct {
		name   string
		want   *AuthParameters
		before func()
	}{
		{
			name: "default",
			want: &AuthParameters{
				FixedProjectID:                 testutil.P(""),
				QuotaProjectID:                 testutil.P(""),
				OAuthClientID:                  testutil.P(""),
				OAuthClientSecret:              testutil.P(""),
				OAuthRedirectURI:               testutil.P(""),
				OAuthRedirectTargetServingPath: testutil.P("/oauth/callback"),
				OAuthStateSuffix:               testutil.P(""),
				GRPCConnPool:                   testutil.P(8),
			},
			before: func() {
				os.Args = []string{os.Args[0]}
				flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			prepareFlagParsingTest(t)
			tc.before()
			store := &AuthParameters{}
			ResetStore()
			AddStore(store)
			err := Parse()
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tc.want, store); diff != "" {
				t.Errorf("unexpected result (-want +got)\n%s", diff)
			}
		})
	}
}

// TestAuthParameters_GetOAuthConfig verifies OAuth config generation, scope merging, deduplication, and RFC 6749 token validation.
func TestAuthParameters_GetOAuthConfig(t *testing.T) {
	baseParams := func() *AuthParameters {
		return &AuthParameters{
			OAuthClientID:     testutil.P("client-id"),
			OAuthClientSecret: testutil.P("client-secret"),
			OAuthRedirectURI:  testutil.P("https://example.com/callback"),
		}
	}

	testCases := []struct {
		name             string
		params           *AuthParameters
		additionalScopes []string
		want             *oauth2.Config
		wantErr          bool
	}{
		// Uses only DefaultOAuthScope when no additional scopes are provided.
		{
			name:             "default scope only",
			params:           baseParams(),
			additionalScopes: nil,
			want: &oauth2.Config{
				ClientID:     "client-id",
				ClientSecret: "client-secret",
				RedirectURL:  "https://example.com/callback",
				Scopes:       []string{DefaultOAuthScope},
				Endpoint:     google.Endpoint,
			},
		},
		// Appends trimmed additional scopes, ignores empty entries, and deduplicates preserving first-seen order.
		{
			name:   "merges trims and deduplicates additional scopes",
			params: baseParams(),
			additionalScopes: []string{
				"  https://www.googleapis.com/auth/drive.readonly  ",
				"",
				"   ",
				DefaultOAuthScope,
				"https://www.googleapis.com/auth/userinfo.email",
				"https://www.googleapis.com/auth/drive.readonly",
			},
			want: &oauth2.Config{
				ClientID:     "client-id",
				ClientSecret: "client-secret",
				RedirectURL:  "https://example.com/callback",
				Scopes: []string{
					DefaultOAuthScope,
					"https://www.googleapis.com/auth/drive.readonly",
					"https://www.googleapis.com/auth/userinfo.email",
				},
				Endpoint: google.Endpoint,
			},
		},
		// Accepts every RFC 6749 section 3.3 scope-token boundary byte (0x21 '!', 0x23 '#', 0x5B '[', 0x5D ']', 0x7E '~').
		{
			name:   "accepts RFC 6749 section 3.3 boundary characters",
			params: baseParams(),
			additionalScopes: []string{
				"scope:!#[]~",
			},
			want: &oauth2.Config{
				ClientID:     "client-id",
				ClientSecret: "client-secret",
				RedirectURL:  "https://example.com/callback",
				Scopes: []string{
					DefaultOAuthScope,
					"scope:!#[]~",
				},
				Endpoint: google.Endpoint,
			},
		},
		// Rejects an additional scope containing internal whitespace.
		{
			name:   "rejects scope with internal whitespace",
			params: baseParams(),
			additionalScopes: []string{
				"https://www.googleapis.com/auth/drive https://www.googleapis.com/auth/userinfo.email",
			},
			wantErr: true,
		},
		// Rejects an additional scope containing double quotes disallowed by RFC 6749 section 3.3.
		{
			name:   "rejects scope with double quote",
			params: baseParams(),
			additionalScopes: []string{
				`https://www.googleapis.com/auth/"drive"`,
			},
			wantErr: true,
		},
		// Rejects an additional scope containing a backslash disallowed by RFC 6749 section 3.3.
		{
			name:   "rejects scope with backslash",
			params: baseParams(),
			additionalScopes: []string{
				`https://www.googleapis.com/auth/drive\foo`,
			},
			wantErr: true,
		},
		// Rejects an additional scope containing non-ASCII bytes disallowed by RFC 6749 section 3.3.
		{
			name:   "rejects scope with non-ASCII character",
			params: baseParams(),
			additionalScopes: []string{
				"https://www.googleapis.com/auth/drive-日本語",
			},
			wantErr: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			prepareFlagParsingTest(t)

			got, err := tc.params.GetOAuthConfig(tc.additionalScopes)

			if (err != nil) != tc.wantErr {
				t.Fatalf("GetOAuthConfig() error = %v, wantErr = %v", err, tc.wantErr)
			}
			if tc.wantErr {
				if got != nil {
					t.Errorf("GetOAuthConfig() config = %+v, want nil on error", got)
				}
				return
			}
			if diff := cmp.Diff(tc.want, got, cmpopts.IgnoreUnexported(oauth2.Config{})); diff != "" {
				t.Errorf("GetOAuthConfig() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestAuthParameters_OAuthEnabled(t *testing.T) {
	testCases := []struct {
		name     string
		params   *AuthParameters
		expected bool
	}{
		{
			name: "all set",
			params: &AuthParameters{
				OAuthClientID:                  testutil.P("client-id"),
				OAuthClientSecret:              testutil.P("client-secret"),
				OAuthRedirectURI:               testutil.P("https://example.com/callback"),
				OAuthRedirectTargetServingPath: testutil.P("/oauth/callback"),
			},
			expected: true,
		},
		{
			name: "client id is missing",
			params: &AuthParameters{
				OAuthClientID:                  testutil.P(""),
				OAuthClientSecret:              testutil.P("client-secret"),
				OAuthRedirectURI:               testutil.P("https://example.com/callback"),
				OAuthRedirectTargetServingPath: testutil.P("/oauth/callback"),
			},
			expected: false,
		},
		{
			name: "client secret is missing",
			params: &AuthParameters{
				OAuthClientID:                  testutil.P("client-id"),
				OAuthClientSecret:              testutil.P(""),
				OAuthRedirectURI:               testutil.P("https://example.com/callback"),
				OAuthRedirectTargetServingPath: testutil.P("/oauth/callback"),
			},
			expected: false,
		},
		{
			name: "callback url is missing",
			params: &AuthParameters{
				OAuthClientID:                  testutil.P("client-id"),
				OAuthClientSecret:              testutil.P("client-secret"),
				OAuthRedirectURI:               testutil.P(""),
				OAuthRedirectTargetServingPath: testutil.P("/oauth/callback"),
			},
			expected: false,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			prepareFlagParsingTest(t)
			got := tc.params.OAuthEnabled()
			if got != tc.expected {
				t.Errorf("unexpected result, got %v, want %v", got, tc.expected)
			}
		})
	}
}

func TestAuthParameters_PostProcess(t *testing.T) {
	testCases := []struct {
		name      string
		params    *AuthParameters
		expectErr bool
	}{
		{
			name: "valid: no auth params",
			params: &AuthParameters{
				OAuthClientID:     testutil.P(""),
				OAuthClientSecret: testutil.P(""),
				OAuthRedirectURI:  testutil.P(""),
				GRPCConnPool:      testutil.P(8),
			},
			expectErr: false,
		},
		{
			name: "valid: oauth params",
			params: &AuthParameters{
				OAuthClientID:                  testutil.P("id"),
				OAuthClientSecret:              testutil.P("secret"),
				OAuthRedirectURI:               testutil.P("uri"),
				OAuthRedirectTargetServingPath: testutil.P("/oauth/callback"),
				GRPCConnPool:                   testutil.P(8),
			},
			expectErr: false,
		},
		{
			name: "invalid: client id without secret",
			params: &AuthParameters{
				OAuthClientID:     testutil.P("id"),
				OAuthClientSecret: testutil.P(""),
				OAuthRedirectURI:  testutil.P("uri"),
				GRPCConnPool:      testutil.P(8),
			},
			expectErr: true,
		},
		{
			name: "invalid: client secret without id",
			params: &AuthParameters{
				OAuthClientID:     testutil.P(""),
				OAuthClientSecret: testutil.P("secret"),
				OAuthRedirectURI:  testutil.P("uri"),
				GRPCConnPool:      testutil.P(8),
			},
			expectErr: true,
		},
		{
			name: "invalid: client id without redirect uri",
			params: &AuthParameters{
				OAuthClientID:     testutil.P("id"),
				OAuthClientSecret: testutil.P("secret"),
				OAuthRedirectURI:  testutil.P(""),
				GRPCConnPool:      testutil.P(8),
			},
			expectErr: true,
		},
		{
			name: "invalid: non-positive grpc conn pool",
			params: &AuthParameters{
				OAuthClientID:     testutil.P(""),
				OAuthClientSecret: testutil.P(""),
				OAuthRedirectURI:  testutil.P(""),
				GRPCConnPool:      testutil.P(0),
			},
			expectErr: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.params.PostProcess()
			if (err != nil) != tc.expectErr {
				t.Errorf("PostProcess() error = %v, expectErr %v", err, tc.expectErr)
			}
		})
	}
}
