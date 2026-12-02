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

package index

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/parameters"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil"
)

// TestInitDefaultTagGenerators verifies that package initialization registers BaseTagGenerator before ServerBaseMetaTagGenerator.
func TestInitDefaultTagGenerators(t *testing.T) {
	testCases := []struct {
		name             string
		frontendBasePath *string
		serverBasePath   *string
		want             []string
	}{
		// Emits default <base> and <meta> tags in registration order when server parameters are nil.
		{
			name:             "default nil parameters",
			frontendBasePath: nil,
			serverBasePath:   nil,
			want: []string{
				`<base href="/">`,
				`<meta id="server-base-path" content="">`,
			},
		},
		// Emits configured <base> and <meta> tags in registration order when both server parameters are set.
		{
			name:             "configured base paths",
			frontendBasePath: testutil.P("/app/"),
			serverBasePath:   testutil.P("/api/"),
			want: []string{
				`<base href="/app/">`,
				`<meta id="server-base-path" content="/api/">`,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			prevFrontendBasePath := parameters.Server.FrontendResourceBasePath
			prevServerBasePath := parameters.Server.BasePath
			t.Cleanup(func() {
				parameters.Server.FrontendResourceBasePath = prevFrontendBasePath
				parameters.Server.BasePath = prevServerBasePath
			})
			parameters.Server.FrontendResourceBasePath = tc.frontendBasePath
			parameters.Server.BasePath = tc.serverBasePath

			got := GenerateTags()

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("GenerateTags() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
