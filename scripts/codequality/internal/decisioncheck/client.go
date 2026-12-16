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
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"cloud.google.com/go/auth"
	"cloud.google.com/go/auth/credentials"
)

const (
	// DefaultDecisionsEndpoint is the Gemini API v1beta endpoint for structured Decisions evaluation.
	DefaultDecisionsEndpoint = "https://generativelanguage.googleapis.com/v1beta/decisions"
	// DefaultDecisionsModel is the default Gemini Decision model identifier.
	DefaultDecisionsModel = "gemini-decision-2"
)

const (
	defaultHTTPTimeout     = 60 * time.Second
	defaultCommandTimeout  = 5 * time.Minute
	maxErrorBodyBytes      = 2048
	cloudPlatformScopeURL  = "https://www.googleapis.com/auth/cloud-platform"
	authorizedUserCredType = "authorized_user"
	unconfiguredSkipReason = "no CODEQUALITY_DECISIONS_API_KEY, GEMINI_API_KEY, CODEQUALITY_DECISIONS_PROJECT, CODEQUALITY_DECISIONS_ENDPOINT, or CODEQUALITY_DECISIONS_COMMAND configured"
	missingADCSkipReason   = "CODEQUALITY_DECISIONS_PROJECT is configured, but no usable GCP ADC credentials were found"
)

var _ Decider = (*HTTPClient)(nil)

// Decider evaluates structured closed-set questions against a shared input context.
type Decider interface {
	// Decide submits req to the Gemini Decisions backend and returns calibrated answers.
	Decide(ctx context.Context, req DecisionRequest) (DecisionResponse, error)
}

// ClientConfig configures HTTPClient requests to the Gemini Decisions API.
type ClientConfig struct {
	// Endpoint overrides DefaultDecisionsEndpoint when non-empty.
	Endpoint string
	// APIKey authenticates via the x-goog-api-key header when non-empty (optional for custom endpoints).
	APIKey string
	// TokenProvider authenticates via Authorization: Bearer when APIKey is empty (optional for custom endpoints).
	TokenProvider auth.TokenProvider
	// QuotaProject sets the x-goog-user-project header when using TokenProvider.
	QuotaProject string
	// HTTPClient optionally overrides the underlying *http.Client.
	HTTPClient *http.Client
}

// DeciderOptions configures credential and transport discovery for TryNewDefaultDecider.
type DeciderOptions struct {
	// Endpoint overrides DefaultDecisionsEndpoint (or VertexDecisionsEndpoint) for HTTP requests when non-empty.
	Endpoint string
	// Command specifies a shell command invoked via stdin/stdout JSON instead of HTTP when non-empty.
	Command string
	// ProjectID specifies the GCP project ID for Vertex AI Decisions requests via ADC.
	ProjectID string
	// Getenv reads environment variables for backend and configuration lookup; a nil callback skips env lookup and falls back to os.Getenv("HOME") for local config path resolution.
	Getenv func(string) string
	// ConfigMkPath optionally overrides ~/.config/khi/codequality.mk for local developer configuration lookup.
	ConfigMkPath string
}

// HTTPClient implements Decider over REST JSON against a Gemini Decisions API endpoint.
type HTTPClient struct {
	endpoint      string
	apiKey        string
	tokenProvider auth.TokenProvider
	quotaProject  string
	httpClient    *http.Client
}

type adcCredentials struct {
	tokenProvider    auth.TokenProvider
	sendQuotaProject bool
}

// VertexDecisionsEndpoint returns the Vertex AI global Decisions API endpoint URL for projectID.
func VertexDecisionsEndpoint(projectID string) string {
	return fmt.Sprintf("https://aiplatform.googleapis.com/v1/projects/%s/locations/global/decisions", url.PathEscape(strings.TrimSpace(projectID)))
}

// NewHTTPClient validates cfg and constructs an HTTPClient for the Gemini Decisions API.
func NewHTTPClient(cfg ClientConfig) (*HTTPClient, error) {
	endpoint := cmp.Or(strings.TrimSpace(cfg.Endpoint), DefaultDecisionsEndpoint)
	apiKey := strings.TrimSpace(cfg.APIKey)
	if endpoint == DefaultDecisionsEndpoint && apiKey == "" && cfg.TokenProvider == nil {
		return nil, fmt.Errorf("either APIKey, TokenProvider, or a custom Endpoint is required")
	}
	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: defaultHTTPTimeout}
	}
	return &HTTPClient{
		endpoint:      endpoint,
		apiKey:        apiKey,
		tokenProvider: cfg.TokenProvider,
		quotaProject:  strings.TrimSpace(cfg.QuotaProject),
		httpClient:    hc,
	}, nil
}

// Decide sends req to the Gemini Decisions endpoint and decodes the calibrated DecisionResponse.
func (c *HTTPClient) Decide(ctx context.Context, req DecisionRequest) (DecisionResponse, error) {
	req.Model = cmp.Or(req.Model, DefaultDecisionsModel)
	payload, err := json.Marshal(req)
	if err != nil {
		return DecisionResponse{}, fmt.Errorf("failed marshaling decision request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(payload))
	if err != nil {
		return DecisionResponse{}, fmt.Errorf("failed creating decision HTTP request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if err := c.applyAuthHeaders(ctx, httpReq); err != nil {
		return DecisionResponse{}, err
	}

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return DecisionResponse{}, fmt.Errorf("decisions API request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))
		return DecisionResponse{}, fmt.Errorf("decisions API HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(errBody)))
	}
	rawBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return DecisionResponse{}, fmt.Errorf("failed reading decisions API response: %w", err)
	}
	return decodeDecisionResponse(rawBody, "decisions API")
}

// TryNewDefaultDecider resolves a command, API key, Vertex AI ADC, or custom HTTP endpoint backend, returning (nil, reason, nil) when unconfigured.
func TryNewDefaultDecider(ctx context.Context, opts DeciderOptions) (Decider, string, error) {
	return tryNewDefaultDecider(ctx, opts, detectScopedADCTokenProvider)
}

// ResolveModel resolves the Gemini Decision model from explicit override, environment, or local config, defaulting to DefaultDecisionsModel.
func ResolveModel(explicit string, getenv func(string) string, configMkPath string) string {
	mkVals := loadNonCIConfigMk(DeciderOptions{Getenv: getenv, ConfigMkPath: configMkPath})
	return cmp.Or(resolveConfigValue(explicit, getenv, mkVals, "CODEQUALITY_DECISIONS_MODEL"), DefaultDecisionsModel)
}

func (c *HTTPClient) applyAuthHeaders(ctx context.Context, req *http.Request) error {
	if c.apiKey != "" {
		req.Header.Set("x-goog-api-key", c.apiKey)
		return nil
	}
	if c.tokenProvider == nil {
		return nil
	}
	tok, err := c.tokenProvider.Token(ctx)
	if err != nil {
		return fmt.Errorf("failed acquiring OAuth token for decisions API: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+tok.Value)
	if c.quotaProject != "" {
		req.Header.Set("x-goog-user-project", c.quotaProject)
	}
	return nil
}

func decodeDecisionResponse(raw []byte, source string) (DecisionResponse, error) {
	var out DecisionResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return DecisionResponse{}, fmt.Errorf("failed decoding %s response: %w", source, err)
	}
	if out.PromptFeedback != nil {
		if reason := strings.TrimSpace(out.PromptFeedback.BlockReason); reason != "" {
			if msg := strings.TrimSpace(out.PromptFeedback.BlockReasonMessage); msg != "" {
				return DecisionResponse{}, fmt.Errorf("decisions API blocked request (reason=%s): %s", reason, msg)
			}
			return DecisionResponse{}, fmt.Errorf("decisions API blocked request (reason=%s)", reason)
		}
	}
	return out, nil
}

func tryNewDefaultDecider(
	ctx context.Context,
	opts DeciderOptions,
	detectADC func(context.Context) (adcCredentials, bool),
) (Decider, string, error) {
	mkVals := loadNonCIConfigMk(opts)
	if cmd := resolveConfigValue(opts.Command, opts.Getenv, mkVals, "CODEQUALITY_DECISIONS_COMMAND"); cmd != "" {
		client, err := NewCommandClient(CommandConfig{Command: cmd})
		if err != nil {
			return nil, "", err
		}
		return client, "", nil
	}
	return resolveHTTPDecider(ctx, opts, mkVals, detectADC)
}

func resolveHTTPDecider(
	ctx context.Context,
	opts DeciderOptions,
	mkVals map[string]string,
	detectADC func(context.Context) (adcCredentials, bool),
) (Decider, string, error) {
	endpoint := resolveConfigValue(opts.Endpoint, opts.Getenv, mkVals, "CODEQUALITY_DECISIONS_ENDPOINT")
	if key := resolveConfigValue("", opts.Getenv, mkVals, "CODEQUALITY_DECISIONS_API_KEY", "GEMINI_API_KEY", "GOOGLE_API_KEY"); key != "" {
		return buildHTTPDecider(ClientConfig{Endpoint: endpoint, APIKey: key})
	}
	if proj := resolveConfigValue(opts.ProjectID, opts.Getenv, mkVals, "CODEQUALITY_DECISIONS_PROJECT"); proj != "" {
		return resolveVertexADCDecider(ctx, proj, endpoint, detectADC)
	}
	if endpoint != "" && endpoint != DefaultDecisionsEndpoint {
		return buildHTTPDecider(ClientConfig{Endpoint: endpoint})
	}
	return nil, unconfiguredSkipReason, nil
}

func resolveVertexADCDecider(
	ctx context.Context,
	projectID string,
	endpoint string,
	detectADC func(context.Context) (adcCredentials, bool),
) (Decider, string, error) {
	adc, ok := detectADC(ctx)
	if !ok {
		return nil, missingADCSkipReason, nil
	}
	quotaProject := ""
	if adc.sendQuotaProject {
		quotaProject = projectID
	}
	return buildHTTPDecider(ClientConfig{
		Endpoint:      cmp.Or(endpoint, VertexDecisionsEndpoint(projectID)),
		TokenProvider: adc.tokenProvider,
		QuotaProject:  quotaProject,
	})
}

func buildHTTPDecider(cfg ClientConfig) (Decider, string, error) {
	client, err := NewHTTPClient(cfg)
	if err != nil {
		return nil, "", err
	}
	return client, "", nil
}

// CODEQUALITY_ALLOW(func_uncovered_lines, external): Ambient GCP service-account ADC detection depends on host environment.
// CODEQUALITY_ALLOW(func_surviving_mutants, external): Ambient GCP service-account ADC detection depends on host environment.
func detectScopedADCTokenProvider(ctx context.Context) (adcCredentials, bool) {
	creds, err := credentials.DetectDefault(&credentials.DetectOptions{
		Scopes: []string{cloudPlatformScopeURL},
	})
	if err != nil {
		return adcCredentials{}, false
	}
	probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if _, err := creds.Token(probeCtx); err != nil {
		return adcCredentials{}, false
	}
	// Only user credentials require x-goog-user-project; service accounts, WIF, and metadata credentials
	// bill the resource project embedded in the Vertex AI URL directly without serviceUsageConsumer.
	return adcCredentials{
		tokenProvider:    creds,
		sendQuotaProject: isUserCredentialJSON(creds.JSON()),
	}, true
}

func isUserCredentialJSON(raw []byte) bool {
	if len(raw) == 0 {
		return false
	}
	var header struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(raw, &header); err != nil {
		return false
	}
	return strings.TrimSpace(header.Type) == authorizedUserCredType
}

func loadNonCIConfigMk(opts DeciderOptions) map[string]string {
	if opts.Getenv != nil && isCIEnvironment(opts.Getenv) {
		return nil
	}
	return parseLocalConfigMk(resolveConfigMkPath(opts.ConfigMkPath, opts.Getenv))
}

// resolveConfigValue returns the first non-empty trimmed value across explicit, getenv (skipped when nil), and mkVals.
func resolveConfigValue(explicit string, getenv func(string) string, mkVals map[string]string, keys ...string) string {
	if trimmed := strings.TrimSpace(explicit); trimmed != "" {
		return trimmed
	}
	if getenv != nil {
		for _, k := range keys {
			if val := strings.TrimSpace(getenv(k)); val != "" {
				return val
			}
		}
	}
	for _, k := range keys {
		if val := mkVals[k]; val != "" {
			return val
		}
	}
	return ""
}

func isCIEnvironment(getenv func(string) string) bool {
	return strings.TrimSpace(getenv("GITHUB_ACTIONS")) == "true" ||
		strings.TrimSpace(getenv("BUILD_ID")) != "" ||
		strings.TrimSpace(getenv("BUILDER_OUTPUT")) != ""
}

// resolveConfigMkPath returns override when non-empty, or <HOME>/.config/khi/codequality.mk using getenv (falling back to os.Getenv when nil).
func resolveConfigMkPath(override string, getenv func(string) string) string {
	if trimmed := strings.TrimSpace(override); trimmed != "" {
		return trimmed
	}
	readEnv := getenv
	if readEnv == nil {
		readEnv = os.Getenv
	}
	home := strings.TrimSpace(readEnv("HOME"))
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".config", "khi", "codequality.mk")
}

func parseLocalConfigMk(path string) map[string]string {
	out := make(map[string]string)
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		for _, sep := range []string{":=", "?=", "="} {
			if k, v, ok := strings.Cut(line, sep); ok {
				out[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
				break
			}
		}
	}
	return out
}
