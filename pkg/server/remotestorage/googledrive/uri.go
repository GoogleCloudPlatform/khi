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

package googledrive

import (
	"fmt"
	"strings"

	"github.com/GoogleCloudPlatform/khi/pkg/parameters"
	"github.com/GoogleCloudPlatform/khi/pkg/server/remotestorage"
)

// ParseDriveURI parses a Google Drive file or folder URI and returns its validated Drive identifier.
// Supported forms are drive://<id>, https://drive.google.com/file/d/<id>[/<action>],
// https://drive.google.com/open?id=<id>, https://drive.google.com/uc?id=<id>,
// https://drive.google.com/drive/folders/<id>, and their /u/<N>/ account-scoped variants.
func ParseDriveURI(rawURI string) (string, error) {
	id, err := parameters.ParseGoogleDriveURI(rawURI)
	if err != nil {
		return "", fmt.Errorf("%w: %w", remotestorage.ErrInvalidArgument, err)
	}
	return id, nil
}

// escapeDriveQueryLiteral escapes backslashes and single quotes for safe interpolation inside Drive v3 single-quoted query literals.
func escapeDriveQueryLiteral(value string) string {
	escaped := strings.ReplaceAll(value, `\`, `\\`)
	return strings.ReplaceAll(escaped, `'`, `\'`)
}
