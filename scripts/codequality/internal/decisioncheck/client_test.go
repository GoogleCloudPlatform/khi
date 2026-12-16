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

package decisioncheck

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cloud.google.com/go/auth"
	"github.com/google/go-cmp/cmp"
)

type staticTokenProvider struct {
	token string
}

type failingTokenProvider struct {
	err error
}

type capturedHTTPRequest struct {
	APIKey       string
	AuthHeader   string
	QuotaProject string
	Model        string
}

type deciderConfigSnapshot struct {
	HasDecider       bool
	SkipReason       string
	HTTPURL          string
	HTTPAPIKey       string
	HTTPQuotaProject string
	HasTokenProvider bool
	CommandText      string
}

func (s staticTokenProvider) Token(context.Context) (*auth.Token, error) {
	return &auth.Token{Value: s.token}, nil
}

func (f failingTokenProvider) Token(context.Context) (*auth.Token, error) {
	return nil, f.err
}

// TestDefaultDecisionsModelAndVertexEndpoint verifies the default V2 model ID and Vertex AI endpoint formatting with trimming and escaping.
func TestDefaultDecisionsModelAndVertexEndpoint(t *testing.T) {
	if DefaultDecisionsModel != "gemini-decision-2" {
		t.Errorf("DefaultDecisionsModel = %q, want %q", DefaultDecisionsModel, "gemini-decision-2")
	}
	testCases := []struct {
		name      string
		projectID string
		want      string
	}{
		// Formats a standard GCP project ID into the Vertex AI global Decisions URL.
		{
			name:      "standard project ID",
			projectID: "kubernetes-history-inspector",
			want:      "https://aiplatform.googleapis.com/v1/projects/kubernetes-history-inspector/locations/global/decisions",
		},
		// Trims whitespace and path-escapes reserved characters in the project ID.
		{
			name:      "trims and escapes project ID",
			projectID: "  proj/with space  ",
			want:      "https://aiplatform.googleapis.com/v1/projects/proj%2Fwith%20space/locations/global/decisions",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := VertexDecisionsEndpoint(tc.projectID)
			if got != tc.want {
				t.Errorf("VertexDecisionsEndpoint(%q) = %q, want %q", tc.projectID, got, tc.want)
			}
		})
	}
}

func TestHTTPClientDecide(t *testing.T) {
	pTrue := 0.89
	stubResp := DecisionResponse{
		Answers: map[string]WireAnswer{
			"q1": {Noul: &pTrue, Confidence: 0.91},
		},
	}

	testCases := []struct {
		name         string
		cfg          ClientConfig
		req          DecisionRequest
		wantCaptured capturedHTTPRequest
		wantCallErr  string
		wantResponse DecisionResponse
	}{
		// Sends x-goog-api-key header, defaults model to gemini-decision-2, and decodes calibrated answers.
		{
			name: "API key authentication and default model",
			cfg:  ClientConfig{APIKey: "test-api-key"},
			req:  DecisionRequest{Input: "ctx", Questions: map[string]WireQuestion{"q1": {Type: QuestionTypeNoul, Instructions: "ok?"}}},
			wantCaptured: capturedHTTPRequest{
				APIKey: "test-api-key",
				Model:  DefaultDecisionsModel,
			},
			wantResponse: stubResp,
		},
		// Sends Authorization Bearer token and x-goog-user-project headers when configured with OAuth TokenProvider and QuotaProject.
		{
			name: "OAuth token provider with quota project header",
			cfg:  ClientConfig{TokenProvider: staticTokenProvider{token: "tok-xyz"}, QuotaProject: "proj-123"},
			req:  DecisionRequest{Input: "ctx"},
			wantCaptured: capturedHTTPRequest{
				AuthHeader:   "Bearer tok-xyz",
				QuotaProject: "proj-123",
				Model:        DefaultDecisionsModel,
			},
			wantResponse: stubResp,
		},
		// Omits x-goog-user-project when QuotaProject is empty (for service accounts and workload identity).
		{
			name: "OAuth token provider without quota project omits header",
			cfg:  ClientConfig{TokenProvider: staticTokenProvider{token: "tok-sa"}},
			req:  DecisionRequest{Input: "ctx"},
			wantCaptured: capturedHTTPRequest{
				AuthHeader: "Bearer tok-sa",
				Model:      DefaultDecisionsModel,
			},
			wantResponse: stubResp,
		},
		// Omits authentication headers when targeting a custom endpoint without APIKey or TokenProvider.
		{
			name: "custom endpoint without credentials omits auth headers",
			cfg:  ClientConfig{},
			req:  DecisionRequest{Input: "ctx"},
			wantCaptured: capturedHTTPRequest{
				Model: DefaultDecisionsModel,
			},
			wantResponse: stubResp,
		},
		// Returns a descriptive error when the OAuth TokenProvider fails to supply a token.
		{
			name:        "OAuth token provider error fails request",
			cfg:         ClientConfig{TokenProvider: failingTokenProvider{err: errors.New("token boom")}},
			req:         DecisionRequest{Input: "ctx"},
			wantCallErr: "failed acquiring OAuth token",
		},
		// Returns a descriptive error containing the HTTP status code when the server responds with 500.
		{
			name: "non-200 HTTP status propagates descriptive error",
			cfg:  ClientConfig{APIKey: "test-api-key"},
			req:  DecisionRequest{Input: "trigger-500"},
			wantCaptured: capturedHTTPRequest{
				APIKey: "test-api-key",
				Model:  DefaultDecisionsModel,
			},
			wantCallErr: "HTTP 500",
		},
		// Returns a decode error when the HTTP 200 body is not valid JSON.
		{
			name: "invalid JSON response propagates decode error",
			cfg:  ClientConfig{APIKey: "test-api-key"},
			req:  DecisionRequest{Input: "trigger-invalid-json"},
			wantCaptured: capturedHTTPRequest{
				APIKey: "test-api-key",
				Model:  DefaultDecisionsModel,
			},
			wantCallErr: "failed decoding decisions API response",
		},
		// Returns a descriptive error including block_reason and block_reason_message when HTTP 200 carries prompt_feedback.
		{
			name: "prompt_feedback block with message fails request",
			cfg:  ClientConfig{APIKey: "test-api-key"},
			req:  DecisionRequest{Input: "trigger-blocked-msg"},
			wantCaptured: capturedHTTPRequest{
				APIKey: "test-api-key",
				Model:  DefaultDecisionsModel,
			},
			wantCallErr: "decisions API blocked request (reason=safety): policy triggered",
		},
		// Returns a descriptive error without trailing colon when prompt_feedback omits block_reason_message.
		{
			name: "prompt_feedback block without message fails request",
			cfg:  ClientConfig{APIKey: "test-api-key"},
			req:  DecisionRequest{Input: "trigger-blocked-nomsg"},
			wantCaptured: capturedHTTPRequest{
				APIKey: "test-api-key",
				Model:  DefaultDecisionsModel,
			},
			wantCallErr: "decisions API blocked request (reason=prohibited_content)",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			srv, captured := newStubDecisionServer(t, stubResp)
			defer srv.Close()
			cfg := tc.cfg
			cfg.Endpoint = srv.URL
			cfg.HTTPClient = srv.Client()
			client, err := NewHTTPClient(cfg)
			if err != nil {
				t.Fatalf("NewHTTPClient() unexpected error: %v", err)
			}

			gotResp, callErr := client.Decide(context.Background(), tc.req)

			assertDecideOutcome(t, callErr, tc.wantCallErr, tc.wantResponse, gotResp)
			if diff := cmp.Diff(tc.wantCaptured, *captured); diff != "" {
				t.Errorf("captured HTTP request mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestNewHTTPClientRejectsMissingCredentials verifies that constructing an HTTPClient with DefaultDecisionsEndpoint and no credentials fails.
func TestNewHTTPClientRejectsMissingCredentials(t *testing.T) {
	_, err := NewHTTPClient(ClientConfig{})

	if err == nil {
		t.Errorf("NewHTTPClient(empty) expected error, got nil")
	}
}

func TestNewHTTPClientConfig(t *testing.T) {
	customHTTP := &http.Client{Timeout: 5 * time.Second}
	type clientConfigSnapshot struct {
		Endpoint       string
		APIKey         string
		QuotaProject   string
		Timeout        time.Duration
		UsesCustomHTTP bool
	}
	testCases := []struct {
		name string
		cfg  ClientConfig
		want clientConfigSnapshot
	}{
		// Applies DefaultDecisionsEndpoint and defaultHTTPTimeout when Endpoint and HTTPClient are omitted.
		{
			name: "default endpoint and HTTP client",
			cfg:  ClientConfig{APIKey: "  test-key  "},
			want: clientConfigSnapshot{
				Endpoint:       DefaultDecisionsEndpoint,
				APIKey:         "test-key",
				Timeout:        defaultHTTPTimeout,
				UsesCustomHTTP: false,
			},
		},
		// Accepts TokenProvider alone when targeting DefaultDecisionsEndpoint without an APIKey.
		{
			name: "default endpoint with OAuth token provider",
			cfg:  ClientConfig{TokenProvider: staticTokenProvider{token: "tok"}},
			want: clientConfigSnapshot{
				Endpoint: DefaultDecisionsEndpoint,
				Timeout:  defaultHTTPTimeout,
			},
		},
		// Accepts a custom non-default endpoint without APIKey or TokenProvider for local proxy use.
		{
			name: "custom endpoint without credentials",
			cfg:  ClientConfig{Endpoint: "http://127.0.0.1:8080/v1beta/decisions"},
			want: clientConfigSnapshot{
				Endpoint: "http://127.0.0.1:8080/v1beta/decisions",
				Timeout:  defaultHTTPTimeout,
			},
		},
		// Preserves custom HTTPClient, endpoint, and trimmed quota project when explicitly configured.
		{
			name: "explicit custom endpoint and HTTP client",
			cfg: ClientConfig{
				Endpoint:      "  https://example.test/v1beta/decisions  ",
				TokenProvider: staticTokenProvider{token: "tok"},
				QuotaProject:  "  proj-custom  ",
				HTTPClient:    customHTTP,
			},
			want: clientConfigSnapshot{
				Endpoint:       "https://example.test/v1beta/decisions",
				QuotaProject:   "proj-custom",
				Timeout:        5 * time.Second,
				UsesCustomHTTP: true,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			client, err := NewHTTPClient(tc.cfg)

			if err != nil {
				t.Fatalf("NewHTTPClient() unexpected error: %v", err)
			}
			if client.httpClient == nil {
				t.Fatalf("client.httpClient = nil, want non-nil")
			}
			got := clientConfigSnapshot{
				Endpoint:       client.endpoint,
				APIKey:         client.apiKey,
				QuotaProject:   client.quotaProject,
				Timeout:        client.httpClient.Timeout,
				UsesCustomHTTP: client.httpClient == customHTTP,
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("client configuration mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestTryNewDefaultDecider(t *testing.T) {
	tmpMk := filepath.Join(t.TempDir(), "codequality.mk")
	mkContent := "# comment\nexport CODEQUALITY_DECISIONS_API_KEY := \"mk-key-123\"\n"
	if err := os.WriteFile(tmpMk, []byte(mkContent), 0o600); err != nil {
		t.Fatalf("WriteFile error: %v", err)
	}
	missingMk := filepath.Join(t.TempDir(), "missing.mk")

	testCases := []struct {
		name   string
		opts   DeciderOptions
		getenv func(string) string
		want   deciderConfigSnapshot
	}{
		// Reads CODEQUALITY_DECISIONS_API_KEY from local codequality.mk when running outside CI.
		{
			name:   "local run resolves key from codequality.mk",
			opts:   DeciderOptions{ConfigMkPath: tmpMk},
			getenv: func(string) string { return "" },
			want: deciderConfigSnapshot{
				HasDecider: true,
				HTTPURL:    DefaultDecisionsEndpoint,
				HTTPAPIKey: "mk-key-123",
			},
		},
		// Ignores local codequality.mk in CI and returns a graceful skip reason when env keys are unset.
		{
			name:   "CI run ignores local mk file and skips cleanly without env key",
			opts:   DeciderOptions{ConfigMkPath: tmpMk},
			getenv: mapTestGetenv(map[string]string{"GITHUB_ACTIONS": "true"}),
			want: deciderConfigSnapshot{
				HasDecider: false,
				SkipReason: unconfiguredSkipReason,
			},
		},
		// Resolves GEMINI_API_KEY from environment variables before local codequality.mk and project settings.
		{
			name: "environment variable key takes precedence over mk and project",
			opts: DeciderOptions{ProjectID: "proj-ignored", ConfigMkPath: tmpMk},
			getenv: mapTestGetenv(map[string]string{
				"GEMINI_API_KEY": "env-key-456",
			}),
			want: deciderConfigSnapshot{
				HasDecider: true,
				HTTPURL:    DefaultDecisionsEndpoint,
				HTTPAPIKey: "env-key-456",
			},
		},
		// Prefers CODEQUALITY_DECISIONS_COMMAND over GEMINI_API_KEY and project settings.
		{
			name: "command transport takes precedence over API key and project",
			opts: DeciderOptions{ProjectID: "proj-ignored", ConfigMkPath: tmpMk},
			getenv: mapTestGetenv(map[string]string{
				"CODEQUALITY_DECISIONS_COMMAND": "/usr/local/bin/adapter --stdio",
				"GEMINI_API_KEY":                "env-key-456",
			}),
			want: deciderConfigSnapshot{
				HasDecider:  true,
				CommandText: "/usr/local/bin/adapter --stdio",
			},
		},
		// Constructs an unauthenticated HTTPClient when CODEQUALITY_DECISIONS_ENDPOINT points to a custom URL.
		{
			name: "custom endpoint without API key succeeds",
			opts: DeciderOptions{ConfigMkPath: missingMk},
			getenv: mapTestGetenv(map[string]string{
				"CODEQUALITY_DECISIONS_ENDPOINT": "http://127.0.0.1:8080/v1beta/decisions",
			}),
			want: deciderConfigSnapshot{
				HasDecider: true,
				HTTPURL:    "http://127.0.0.1:8080/v1beta/decisions",
			},
		},
		// Skips cleanly when CODEQUALITY_DECISIONS_ENDPOINT matches DefaultDecisionsEndpoint without credentials.
		{
			name: "default endpoint without credentials skips cleanly",
			opts: DeciderOptions{ConfigMkPath: missingMk},
			getenv: mapTestGetenv(map[string]string{
				"CODEQUALITY_DECISIONS_ENDPOINT": DefaultDecisionsEndpoint,
			}),
			want: deciderConfigSnapshot{
				HasDecider: false,
				SkipReason: unconfiguredSkipReason,
			},
		},
		// Forwards both explicit Endpoint and APIKey when both are configured.
		{
			name: "custom endpoint with API key forwards both",
			opts: DeciderOptions{
				Endpoint:     "https://proxy.example.test/v1beta/decisions",
				ConfigMkPath: tmpMk,
			},
			getenv: func(string) string { return "" },
			want: deciderConfigSnapshot{
				HasDecider: true,
				HTTPURL:    "https://proxy.example.test/v1beta/decisions",
				HTTPAPIKey: "mk-key-123",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			opts := tc.opts
			opts.Getenv = tc.getenv

			dec, skipReason, err := TryNewDefaultDecider(context.Background(), opts)

			if err != nil {
				t.Fatalf("TryNewDefaultDecider() unexpected error: %v", err)
			}
			got := snapshotDecider(dec, skipReason)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("TryNewDefaultDecider() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestTryNewDefaultDeciderProjectADC(t *testing.T) {
	missingMk := filepath.Join(t.TempDir(), "missing.mk")
	testCases := []struct {
		name             string
		endpoint         string
		projectID        string
		adcOK            bool
		sendQuotaProject bool
		wantADCCalls     int
		want             deciderConfigSnapshot
	}{
		// Routes project-configured ADC to VertexDecisionsEndpoint and attaches QuotaProject for user credentials.
		{
			name:             "user credential ADC defaults to Vertex endpoint with quota project",
			projectID:        "proj-adc",
			adcOK:            true,
			sendQuotaProject: true,
			wantADCCalls:     1,
			want: deciderConfigSnapshot{
				HasDecider:       true,
				HTTPURL:          "https://aiplatform.googleapis.com/v1/projects/proj-adc/locations/global/decisions",
				HTTPQuotaProject: "proj-adc",
				HasTokenProvider: true,
			},
		},
		// Omits QuotaProject for non-user ADC credentials such as service accounts, WIF, and GCE metadata.
		{
			name:             "non-user ADC defaults to Vertex endpoint without quota project",
			projectID:        "proj-adc",
			adcOK:            true,
			sendQuotaProject: false,
			wantADCCalls:     1,
			want: deciderConfigSnapshot{
				HasDecider:       true,
				HTTPURL:          "https://aiplatform.googleapis.com/v1/projects/proj-adc/locations/global/decisions",
				HTTPQuotaProject: "",
				HasTokenProvider: true,
			},
		},
		// Preserves an explicit regional or proxy endpoint when paired with project ADC.
		{
			name:             "explicit endpoint overrides default Vertex URL",
			endpoint:         "https://aiplatform.us.rep.googleapis.com/v1/projects/proj-adc/locations/us/decisions",
			projectID:        "proj-adc",
			adcOK:            true,
			sendQuotaProject: true,
			wantADCCalls:     1,
			want: deciderConfigSnapshot{
				HasDecider:       true,
				HTTPURL:          "https://aiplatform.us.rep.googleapis.com/v1/projects/proj-adc/locations/us/decisions",
				HTTPQuotaProject: "proj-adc",
				HasTokenProvider: true,
			},
		},
		// Returns an explicit ADC skip reason when a project is configured without usable ADC.
		{
			name:         "ADC failure returns missing-ADC skip reason",
			projectID:    "proj-missing-adc",
			adcOK:        false,
			wantADCCalls: 1,
			want: deciderConfigSnapshot{
				HasDecider: false,
				SkipReason: missingADCSkipReason,
			},
		},
		// Does not fall through to an unauthenticated custom endpoint when project ADC probing fails.
		{
			name:         "ADC failure with custom endpoint still skips instead of sending unauthenticated traffic",
			endpoint:     "https://aiplatform.eu.rep.googleapis.com/v1/projects/proj-adc/locations/eu/decisions",
			projectID:    "proj-adc",
			adcOK:        false,
			wantADCCalls: 1,
			want: deciderConfigSnapshot{
				HasDecider: false,
				SkipReason: missingADCSkipReason,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var adcCalls int
			stubDetectADC := func(context.Context) (adcCredentials, bool) {
				adcCalls++
				if !tc.adcOK {
					return adcCredentials{}, false
				}
				return adcCredentials{
					tokenProvider:    staticTokenProvider{token: "adc-tok"},
					sendQuotaProject: tc.sendQuotaProject,
				}, true
			}

			dec, skipReason, err := tryNewDefaultDecider(context.Background(), DeciderOptions{
				Endpoint:     tc.endpoint,
				ProjectID:    tc.projectID,
				Getenv:       func(string) string { return "" },
				ConfigMkPath: missingMk,
			}, stubDetectADC)

			if err != nil {
				t.Fatalf("tryNewDefaultDecider() unexpected error: %v", err)
			}
			if adcCalls != tc.wantADCCalls {
				t.Errorf("detectADC calls = %d, want %d", adcCalls, tc.wantADCCalls)
			}
			got := snapshotDecider(dec, skipReason)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("tryNewDefaultDecider() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestIsUserCredentialJSON(t *testing.T) {
	testCases := []struct {
		name string
		raw  []byte
		want bool
	}{
		// Identifies authorized_user ADC JSON as user credentials requiring x-goog-user-project.
		{name: "authorized_user", raw: []byte(`{"type":"authorized_user"}`), want: true},
		// Trims surrounding whitespace around the authorized_user type value.
		{name: "authorized_user with whitespace", raw: []byte(`{"type":"  authorized_user  "}`), want: true},
		// Returns false for service account key JSON.
		{name: "service_account", raw: []byte(`{"type":"service_account"}`), want: false},
		// Returns false for Workload Identity Federation external_account JSON.
		{name: "external_account", raw: []byte(`{"type":"external_account"}`), want: false},
		// Returns false for impersonated service account JSON.
		{name: "impersonated_service_account", raw: []byte(`{"type":"impersonated_service_account"}`), want: false},
		// Returns false when ADC came from GCE/Cloud Build metadata (nil JSON bytes).
		{name: "nil metadata bytes", raw: nil, want: false},
		// Returns false for empty bytes.
		{name: "empty bytes", raw: []byte{}, want: false},
		// Returns false for malformed JSON payloads.
		{name: "invalid JSON", raw: []byte(`{not-json`), want: false},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isUserCredentialJSON(tc.raw); got != tc.want {
				t.Errorf("isUserCredentialJSON(%q) = %v, want %v", string(tc.raw), got, tc.want)
			}
		})
	}
}

// TestResolveAPIKeyReturnsEmptyWhenUnconfigured verifies that API key resolution returns empty string when neither env vars nor codequality.mk define a key.
func TestResolveAPIKeyReturnsEmptyWhenUnconfigured(t *testing.T) {
	emptyMk := filepath.Join(t.TempDir(), "empty.mk")
	if err := os.WriteFile(emptyMk, []byte("# no keys configured\nOTHER_VAR=value\n"), 0o600); err != nil {
		t.Fatalf("WriteFile error: %v", err)
	}

	mkVals := loadNonCIConfigMk(DeciderOptions{ConfigMkPath: emptyMk})
	got := resolveConfigValue("", nil, mkVals, "CODEQUALITY_DECISIONS_API_KEY", "GEMINI_API_KEY", "GOOGLE_API_KEY")

	if got != "" {
		t.Errorf("resolveConfigValue() = %q, want empty string", got)
	}
}

func TestResolveDecisionsProject(t *testing.T) {
	testCases := []struct {
		name string
		opts DeciderOptions
		want string
	}{
		// Prefers trimmed explicit ProjectID over CODEQUALITY_DECISIONS_PROJECT from Getenv.
		{
			name: "explicit ProjectID takes precedence",
			opts: DeciderOptions{
				ProjectID: "  explicit-proj  ",
				Getenv:    mapTestGetenv(map[string]string{"CODEQUALITY_DECISIONS_PROJECT": "env-proj"}),
			},
			want: "explicit-proj",
		},
		// Returns empty string safely when ProjectID is unset and Getenv is nil.
		{
			name: "nil Getenv returns empty",
			opts: DeciderOptions{},
			want: "",
		},
		// Falls back to trimmed CODEQUALITY_DECISIONS_PROJECT when ProjectID is unset.
		{
			name: "env CODEQUALITY_DECISIONS_PROJECT fallback",
			opts: DeciderOptions{
				Getenv: mapTestGetenv(map[string]string{"CODEQUALITY_DECISIONS_PROJECT": "  env-proj  "}),
			},
			want: "env-proj",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveConfigValue(tc.opts.ProjectID, tc.opts.Getenv, nil, "CODEQUALITY_DECISIONS_PROJECT")

			if got != tc.want {
				t.Errorf("resolveConfigValue(project) = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestResolveModel(t *testing.T) {
	tmpMk := filepath.Join(t.TempDir(), "codequality.mk")
	if err := os.WriteFile(tmpMk, []byte("CODEQUALITY_DECISIONS_MODEL=mk-model\n"), 0o600); err != nil {
		t.Fatalf("WriteFile error: %v", err)
	}

	testCases := []struct {
		name     string
		explicit string
		getenv   func(string) string
		want     string
	}{
		// Prefers an explicit trimmed model override over environment variables and local config.
		{
			name:     "explicit override takes precedence",
			explicit: "  explicit-model  ",
			getenv:   mapTestGetenv(map[string]string{"CODEQUALITY_DECISIONS_MODEL": "env-model"}),
			want:     "explicit-model",
		},
		// Uses CODEQUALITY_DECISIONS_MODEL from the environment before falling back to local config.
		{
			name:   "environment override takes precedence over local config",
			getenv: mapTestGetenv(map[string]string{"CODEQUALITY_DECISIONS_MODEL": "  env-model  "}),
			want:   "env-model",
		},
		// Reads CODEQUALITY_DECISIONS_MODEL from local codequality.mk outside CI when unset in env.
		{
			name:   "local config fallback outside CI",
			getenv: func(string) string { return "" },
			want:   "mk-model",
		},
		// Ignores local codequality.mk in CI and defaults to DefaultDecisionsModel when env is unset.
		{
			name:   "CI ignores local config and uses default model",
			getenv: mapTestGetenv(map[string]string{"GITHUB_ACTIONS": "true"}),
			want:   DefaultDecisionsModel,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := ResolveModel(tc.explicit, tc.getenv, tmpMk)

			if got != tc.want {
				t.Errorf("ResolveModel() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestResolveConfigMkPath(t *testing.T) {
	fakeHome := t.TempDir()
	testCases := []struct {
		name     string
		override string
		homeDir  string
		getenv   func(string) string
		want     string
	}{
		// Returns the explicit trimmed override path unchanged when provided.
		{
			name:     "explicit override path",
			override: "  /tmp/custom-codequality.mk  ",
			homeDir:  fakeHome,
			want:     "/tmp/custom-codequality.mk",
		},
		// Falls back to os.Getenv("HOME") when getenv callback is nil.
		{
			name:    "default path under HOME with nil getenv",
			homeDir: fakeHome,
			want:    filepath.Join(fakeHome, ".config", "khi", "codequality.mk"),
		},
		// Resolves HOME from the injected getenv callback without reading process environment.
		{
			name:    "default path under HOME from injected getenv",
			homeDir: fakeHome,
			getenv:  mapTestGetenv(map[string]string{"HOME": "/injected/home"}),
			want:    filepath.Join("/injected/home", ".config", "khi", "codequality.mk"),
		},
		// Returns empty string when injected getenv reports blank HOME.
		{
			name:    "blank HOME returns empty path",
			homeDir: fakeHome,
			getenv:  func(string) string { return "" },
			want:    "",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", tc.homeDir)

			got := resolveConfigMkPath(tc.override, tc.getenv)

			if got != tc.want {
				t.Errorf("resolveConfigMkPath(%q) = %q, want %q", tc.override, got, tc.want)
			}
		})
	}
}

func TestParseLocalConfigMk(t *testing.T) {
	mkPath := filepath.Join(t.TempDir(), "codequality.mk")
	mkContent := `# GEMINI_API_KEY=ignored-comment

include extra.mk
export CODEQUALITY_DECISIONS_API_KEY := "mk-key-123"
CODEQUALITY_DECISIONS_PROJECT ?= 'proj-1'
GOOGLE_API_KEY = plain-key
`
	if err := os.WriteFile(mkPath, []byte(mkContent), 0o600); err != nil {
		t.Fatalf("WriteFile error: %v", err)
	}
	testCases := []struct {
		name string
		path string
		want map[string]string
	}{
		// Parses :=, ?=, and = assignments with quote trimming while ignoring blanks, # comments containing =, and non-assignment lines.
		{
			name: "parses assignments and skips comments and non-assignments",
			path: mkPath,
			want: map[string]string{
				"CODEQUALITY_DECISIONS_API_KEY": "mk-key-123",
				"CODEQUALITY_DECISIONS_PROJECT": "proj-1",
				"GOOGLE_API_KEY":                "plain-key",
			},
		},
		// Returns an empty map when the config file does not exist.
		{
			name: "missing file returns empty map",
			path: filepath.Join(t.TempDir(), "does-not-exist.mk"),
			want: map[string]string{},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := parseLocalConfigMk(tc.path)

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("parseLocalConfigMk(%q) mismatch (-want +got):\n%s", tc.path, diff)
			}
		})
	}
}

func snapshotDecider(dec Decider, skipReason string) deciderConfigSnapshot {
	snap := deciderConfigSnapshot{
		HasDecider: dec != nil,
		SkipReason: skipReason,
	}
	switch typed := dec.(type) {
	case *HTTPClient:
		snap.HTTPURL = typed.endpoint
		snap.HTTPAPIKey = typed.apiKey
		snap.HTTPQuotaProject = typed.quotaProject
		snap.HasTokenProvider = typed.tokenProvider != nil
	case *CommandClient:
		snap.CommandText = typed.command
	}
	return snap
}

func mapTestGetenv(env map[string]string) func(string) string {
	return func(key string) string {
		return env[key]
	}
}

func newStubDecisionServer(t *testing.T, stubResp DecisionResponse) (*httptest.Server, *capturedHTTPRequest) {
	t.Helper()
	captured := &capturedHTTPRequest{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured.APIKey = r.Header.Get("x-goog-api-key")
		captured.AuthHeader = r.Header.Get("Authorization")
		captured.QuotaProject = r.Header.Get("x-goog-user-project")
		var req DecisionRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		captured.Model = req.Model
		respBody := stubResp
		switch req.Input {
		case "trigger-500":
			http.Error(w, "upstream failure", http.StatusInternalServerError)
			return
		case "trigger-invalid-json":
			_, _ = w.Write([]byte("{not-json"))
			return
		case "trigger-blocked-msg":
			respBody = DecisionResponse{
				PromptFeedback: &PromptFeedback{BlockReason: "safety", BlockReasonMessage: "policy triggered"},
			}
		case "trigger-blocked-nomsg":
			respBody = DecisionResponse{
				PromptFeedback: &PromptFeedback{BlockReason: "prohibited_content"},
			}
		}
		if err := json.NewEncoder(w).Encode(respBody); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
	}))
	return srv, captured
}

func assertDecideOutcome(t *testing.T, callErr error, wantCallErr string, wantResp DecisionResponse, gotResp DecisionResponse) {
	t.Helper()
	if wantCallErr != "" {
		if callErr == nil || !strings.Contains(callErr.Error(), wantCallErr) {
			t.Errorf("Decide() error = %v, want substring %q", callErr, wantCallErr)
		}
		return
	}
	if callErr != nil {
		t.Fatalf("Decide() unexpected error: %v", callErr)
	}
	if diff := cmp.Diff(wantResp, gotResp); diff != "" {
		t.Errorf("Decide() response mismatch (-want +got):\n%s", diff)
	}
}
