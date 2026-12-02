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
	"fmt"
	"html"

	"github.com/GoogleCloudPlatform/khi/pkg/parameters"
)

var (
	_ IndexTagGenerator = (*BaseTagGenerator)(nil)
	_ IndexTagGenerator = (*ServerBaseMetaTagGenerator)(nil)
)

// BaseTagGenerator generates the <base> tag in index.html for relative frontend assets and routes.
// It reads parameters.Server.FrontendResourceBasePath (defaulting to "/" when nil) so KHI can be served under a sub-path.
type BaseTagGenerator struct {
}

// ServerBaseMetaTagGenerator generates a <meta> tag specifying the API base path for the frontend client.
// It reads parameters.Server.BasePath (defaulting to "" when nil), which usually matches BaseTagGenerator but can differ when the Angular dev server and Go backend run on separate origins.
type ServerBaseMetaTagGenerator struct {
}

// GenerateTags implements IndexTagGenerator.
func (b *BaseTagGenerator) GenerateTags() []string {
	basePath := "/"
	if parameters.Server.FrontendResourceBasePath != nil {
		basePath = *parameters.Server.FrontendResourceBasePath
	}
	return []string{fmt.Sprintf(`<base href="%s">`, html.EscapeString(basePath))}
}

// GenerateTags implements IndexTagGenerator.
func (s *ServerBaseMetaTagGenerator) GenerateTags() []string {
	basePath := ""
	if parameters.Server.BasePath != nil {
		basePath = *parameters.Server.BasePath
	}
	return []string{fmt.Sprintf(`<meta id="server-base-path" content="%s">`, html.EscapeString(basePath))}
}
