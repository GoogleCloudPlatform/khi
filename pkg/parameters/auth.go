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
	"fmt"
	"slices"
	"strings"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"

	"github.com/GoogleCloudPlatform/khi/pkg/common/flag"
)

// DefaultOAuthScope is the baseline Google Cloud OAuth 2.0 scope always requested when OAuth is enabled.
const DefaultOAuthScope = "https://www.googleapis.com/auth/cloud-platform"

// Auth holds the singleton instance of AuthParameters.
var Auth *AuthParameters = &AuthParameters{}

var _ ParameterStore = (*AuthParameters)(nil)

// AuthParameters stores parameters related to authentication and Google Cloud access.
type AuthParameters struct {
	// FixedProjectID is a GCP project ID prefilled in the form. User won't be able to edit it from the form.
	FixedProjectID *string

	// QuotaProjectID is a GCP project ID used as the quota project. This is useful when user wants to use KHI against a project with another project with larger logging read quota.
	QuotaProjectID *string

	// OAuthClientID is the client ID used for getting access tokens via OAuth.
	OAuthClientID *string

	// OAuthClientSecret is the client secret used for getting access tokens via OAuth.
	OAuthClientSecret *string

	// OAuthRedirectURI is the callback URL for OAuth. This must be provided as full qualified URL.
	OAuthRedirectURI *string

	// OAuthRedirectTargetServingPath is the path to serve the callback target.
	OAuthRedirectTargetServingPath *string

	// OAuthStateSuffix is the suffix added to the state parameter in OAuth. The state will be generated in the format of `<random-string><suffix>`.
	OAuthStateSuffix *string

	// GRPCConnPool is the gRPC connection pool size for Google Cloud API clients.
	GRPCConnPool *int
}

// PostProcess implements ParameterStore.
func (a *AuthParameters) PostProcess() error {
	if *a.OAuthClientID != "" && *a.OAuthClientSecret == "" {
		return fmt.Errorf("--oauth-client-secret must be set when --oauth-client-id is set")
	}
	if *a.OAuthClientID == "" && *a.OAuthClientSecret != "" {
		return fmt.Errorf("--oauth-client-id must be set when --oauth-client-secret is set")
	}
	if *a.OAuthClientID != "" && *a.OAuthRedirectURI == "" {
		return fmt.Errorf("--oauth-redirect-uri must be set when --oauth-client-id is set")
	}
	if *a.GRPCConnPool <= 0 {
		return fmt.Errorf("--grpc-conn-pool must be positive")
	}
	return nil
}

// Prepare implements ParameterStore.
func (a *AuthParameters) Prepare() error {
	a.GRPCConnPool = flag.Int("grpc-conn-pool", 8, "The gRPC connection pool size for Google Cloud API clients.", "")
	a.FixedProjectID = flag.String("fixed-project-id", "", "A GCP project ID prefilled in the form. User won't be able to edit it from the form.", "KHI_FIXED_PROJECT_ID")
	a.QuotaProjectID = flag.String("quota-project-id", "", "A GCP project ID used as the quota project. This is useful when user wants to use KHI against a project with another project with larger logging read quota.", "")
	a.OAuthClientID = flag.String("oauth-client-id", "", "The client ID used for getting access tokens via OAuth.", "KHI_OAUTH_CLIENT_ID")
	a.OAuthClientSecret = flag.String("oauth-client-secret", "", "The client secret used for getting access tokens via OAuth.", "KHI_OAUTH_CLIENT_SECRET")
	a.OAuthRedirectURI = flag.String("oauth-redirect-uri", "", "The callback URI for OAuth. This must be provided as full qualified URL.", "")
	a.OAuthRedirectTargetServingPath = flag.String("oauth-redirect-target-serving-path", "/oauth/callback", "The path to serve the callback target.", "")
	a.OAuthStateSuffix = flag.String("oauth-state-suffix", "", "The suffix added to the state parameter in OAuth. The state will be generated in the format of `<random-string><suffix>`.", "")
	return nil
}

// OAuthEnabled returns if the oauth based access token resolution is enabled or not.
func (a *AuthParameters) OAuthEnabled() bool {
	if a.OAuthClientID == nil || a.OAuthClientSecret == nil || a.OAuthRedirectURI == nil || a.OAuthRedirectTargetServingPath == nil {
		return false
	}
	return *a.OAuthClientID != "" && *a.OAuthClientSecret != "" && *a.OAuthRedirectURI != "" && *a.OAuthRedirectTargetServingPath != ""
}

// GetOAuthConfig constructs an *oauth2.Config combining DefaultOAuthScope with additionalScopes in deduplicated first-seen order.
// It trims surrounding whitespace, ignores empty entries, and returns an error if any scope violates RFC 6749 section 3.3 token syntax.
func (a *AuthParameters) GetOAuthConfig(additionalScopes []string) (*oauth2.Config, error) {
	scopes, err := mergeOAuthScopes([]string{DefaultOAuthScope}, additionalScopes)
	if err != nil {
		return nil, err
	}
	return &oauth2.Config{
		ClientID:     *a.OAuthClientID,
		ClientSecret: *a.OAuthClientSecret,
		RedirectURL:  *a.OAuthRedirectURI,
		Scopes:       scopes,
		Endpoint:     google.Endpoint,
	}, nil
}

// mergeOAuthScopes validates and deduplicates OAuth 2.0 scopes across scopeGroups while preserving first-seen order.
func mergeOAuthScopes(scopeGroups ...[]string) ([]string, error) {
	merged := make([]string, 0, len(scopeGroups))
	for _, group := range scopeGroups {
		for _, rawScope := range group {
			scope := strings.TrimSpace(rawScope)
			if scope == "" {
				continue
			}
			if err := validateOAuthScope(scope); err != nil {
				return nil, err
			}
			if !slices.Contains(merged, scope) {
				merged = append(merged, scope)
			}
		}
	}
	return merged, nil
}

// validateOAuthScope verifies that scope conforms to RFC 6749 section 3.3 scope-token grammar (%x21 / %x23-5B / %x5D-7E).
func validateOAuthScope(scope string) error {
	for i := 0; i < len(scope); i++ {
		b := scope[i]
		isAllowed := b == 0x21 || (b >= 0x23 && b <= 0x5B) || (b >= 0x5D && b <= 0x7E)
		if !isAllowed {
			return fmt.Errorf("invalid OAuth scope %q: contains disallowed byte 0x%02x", scope, b)
		}
	}
	return nil
}
