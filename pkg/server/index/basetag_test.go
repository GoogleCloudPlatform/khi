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

package index

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/parameters"
	"github.com/GoogleCloudPlatform/khi/pkg/testutil"
)

// TestBaseTagGenerator verifies that BaseTagGenerator formats and escapes the <base> tag from FrontendResourceBasePath.
func TestBaseTagGenerator(t *testing.T) {
	testCases := []struct {
		name     string
		basePath *string
		want     []string
	}{
		// Uses the configured FrontendResourceBasePath directly in the <base> href attribute.
		{
			name:     "With frontend resource base path env",
			basePath: testutil.P("/foo/bar/"),
			want:     []string{`<base href="/foo/bar/">`},
		},
		// Defaults to "/" when FrontendResourceBasePath is nil.
		{
			name:     "With nil frontend resource base path",
			basePath: nil,
			want:     []string{`<base href="/">`},
		},
		// Preserves an explicit empty FrontendResourceBasePath as an empty href attribute.
		{
			name:     "With empty frontend resource base path",
			basePath: testutil.P(""),
			want:     []string{`<base href="">`},
		},
		// Escapes HTML attribute special characters to prevent attribute breakout.
		{
			name:     "Escapes HTML special characters",
			basePath: testutil.P(`/foo/"<>&'bar/`),
			want:     []string{`<base href="/foo/&#34;&lt;&gt;&amp;&#39;bar/">`},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			prevBasePath := parameters.Server.FrontendResourceBasePath
			t.Cleanup(func() {
				parameters.Server.FrontendResourceBasePath = prevBasePath
			})
			parameters.Server.FrontendResourceBasePath = tc.basePath

			got := (&BaseTagGenerator{}).GenerateTags()

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("GenerateTags() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestServerBaseMetaTagGenerator verifies that ServerBaseMetaTagGenerator formats and escapes the server-base-path <meta> tag from BasePath.
func TestServerBaseMetaTagGenerator(t *testing.T) {
	testCases := []struct {
		name     string
		basePath *string
		want     []string
	}{
		// Uses the configured BasePath directly in the <meta> content attribute.
		{
			name:     "With server base path env",
			basePath: testutil.P("/foo/bar/"),
			want:     []string{`<meta id="server-base-path" content="/foo/bar/">`},
		},
		// Defaults to "" when BasePath is nil.
		{
			name:     "With nil server base path",
			basePath: nil,
			want:     []string{`<meta id="server-base-path" content="">`},
		},
		// Preserves an explicit empty BasePath as an empty content attribute.
		{
			name:     "With empty server base path",
			basePath: testutil.P(""),
			want:     []string{`<meta id="server-base-path" content="">`},
		},
		// Escapes HTML attribute special characters to prevent attribute breakout.
		{
			name:     "Escapes HTML special characters",
			basePath: testutil.P(`/foo/"<>&'bar/`),
			want:     []string{`<meta id="server-base-path" content="/foo/&#34;&lt;&gt;&amp;&#39;bar/">`},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			prevBasePath := parameters.Server.BasePath
			t.Cleanup(func() {
				parameters.Server.BasePath = prevBasePath
			})
			parameters.Server.BasePath = tc.basePath

			got := (&ServerBaseMetaTagGenerator{}).GenerateTags()

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("GenerateTags() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
