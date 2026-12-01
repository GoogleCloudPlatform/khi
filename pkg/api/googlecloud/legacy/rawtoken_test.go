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

package legacy

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"golang.org/x/oauth2"
)

// TestRawTokenTokenSource_Token verifies that Token returns an oauth2.Token containing the configured access token.
func TestRawTokenTokenSource_Token(t *testing.T) {
	testCases := []struct {
		name        string
		accessToken string
		want        *oauth2.Token
	}{
		// Returns a token carrying the configured non-empty access token.
		{
			name:        "non-empty access token",
			accessToken: "test-access-token",
			want:        &oauth2.Token{AccessToken: "test-access-token"},
		},
		// Returns a token carrying an empty access token when configured with an empty string.
		{
			name:        "empty access token",
			accessToken: "",
			want:        &oauth2.Token{AccessToken: ""},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			tokenSource := NewRawTokenTokenSource(tc.accessToken)

			got, err := tokenSource.Token()

			if err != nil {
				t.Fatalf("Token() unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.want, got, cmpopts.IgnoreUnexported(oauth2.Token{})); diff != "" {
				t.Errorf("Token() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestRawTokenTokenSource_TokenReturnsIndependentCopies verifies that mutating a returned token does not affect subsequent Token calls.
func TestRawTokenTokenSource_TokenReturnsIndependentCopies(t *testing.T) {
	tokenSource := NewRawTokenTokenSource("original-token")
	firstToken, err := tokenSource.Token()
	if err != nil {
		t.Fatalf("Token() setup unexpected error: %v", err)
	}
	firstToken.AccessToken = "mutated-token"

	secondToken, err := tokenSource.Token()

	if err != nil {
		t.Fatalf("Token() unexpected error: %v", err)
	}
	want := &oauth2.Token{AccessToken: "original-token"}
	if diff := cmp.Diff(want, secondToken, cmpopts.IgnoreUnexported(oauth2.Token{})); diff != "" {
		t.Errorf("Token() mismatch (-want +got):\n%s", diff)
	}
}
