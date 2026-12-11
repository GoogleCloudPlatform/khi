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
	"net/url"
	"strings"

	"github.com/GoogleCloudPlatform/khi/pkg/server/remotestorage"
)

const googleDriveHost = "drive.google.com"

// ParseDriveURI parses a Google Drive file or folder URI and returns its validated Drive identifier.
// Supported forms are drive://<id>, https://drive.google.com/file/d/<id>[/<action>],
// https://drive.google.com/open?id=<id>, https://drive.google.com/uc?id=<id>,
// https://drive.google.com/drive/folders/<id>, and their /u/<N>/ account-scoped variants.
func ParseDriveURI(rawURI string) (string, error) {
	trimmed := strings.TrimSpace(rawURI)
	if trimmed == "" {
		return "", fmt.Errorf("%w: Google Drive URI must not be empty", remotestorage.ErrInvalidArgument)
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("%w: failed to parse Google Drive URI: %w", remotestorage.ErrInvalidArgument, err)
	}

	var id string
	switch strings.ToLower(parsed.Scheme) {
	case "drive":
		id, err = parseDriveSchemeURI(parsed)
	case "https":
		id, err = parseHTTPSDriveURL(parsed)
	default:
		return "", fmt.Errorf("%w: unsupported Google Drive URI scheme %q", remotestorage.ErrInvalidArgument, parsed.Scheme)
	}
	if err != nil {
		return "", err
	}
	if !isValidDriveID(id) {
		return "", fmt.Errorf("%w: invalid Google Drive ID %q", remotestorage.ErrInvalidArgument, id)
	}
	return id, nil
}

func parseDriveSchemeURI(parsed *url.URL) (string, error) {
	if parsed.User != nil || parsed.Port() != "" || parsed.RawQuery != "" {
		return "", fmt.Errorf("%w: malformed drive:// URI", remotestorage.ErrInvalidArgument)
	}
	if parsed.Path != "" && parsed.Path != "/" {
		return "", fmt.Errorf("%w: drive:// URI must not include path segments", remotestorage.ErrInvalidArgument)
	}
	return parsed.Host, nil
}

func parseHTTPSDriveURL(parsed *url.URL) (string, error) {
	if !strings.EqualFold(parsed.Hostname(), googleDriveHost) || parsed.Port() != "" || parsed.User != nil {
		return "", fmt.Errorf("%w: unsupported Google Drive host %q", remotestorage.ErrInvalidArgument, parsed.Host)
	}
	segments := stripAccountIndexPrefix(splitPathSegments(parsed.Path))
	if len(segments) == 0 {
		return "", fmt.Errorf("%w: Google Drive URL is missing a resource path", remotestorage.ErrInvalidArgument)
	}
	return extractIDFromPathSegments(segments, parsed.Query(), parsed.Path)
}

func extractIDFromPathSegments(segments []string, query url.Values, rawPath string) (string, error) {
	switch segments[0] {
	case "open", "uc":
		if len(segments) != 1 {
			return "", fmt.Errorf("%w: unsupported Google Drive URL path %q", remotestorage.ErrInvalidArgument, rawPath)
		}
		return query.Get("id"), nil
	case "file":
		rest := stripAccountIndexPrefix(segments[1:])
		if (len(rest) == 2 || len(rest) == 3) && rest[0] == "d" {
			return rest[1], nil
		}
	case "drive":
		rest := stripAccountIndexPrefix(segments[1:])
		if len(rest) == 2 && rest[0] == "folders" {
			return rest[1], nil
		}
	}
	return "", fmt.Errorf("%w: unsupported Google Drive URL path %q", remotestorage.ErrInvalidArgument, rawPath)
}

func splitPathSegments(rawPath string) []string {
	return strings.FieldsFunc(rawPath, func(r rune) bool {
		return r == '/'
	})
}

func stripAccountIndexPrefix(segments []string) []string {
	if len(segments) >= 2 && segments[0] == "u" && isDecimalDigits(segments[1]) {
		return segments[2:]
	}
	return segments
}

func isDecimalDigits(s string) bool {
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func isValidDriveID(id string) bool {
	if id == "" {
		return false
	}
	for i := range len(id) {
		b := id[i]
		isLower := b >= 'a' && b <= 'z'
		isUpper := b >= 'A' && b <= 'Z'
		isDigit := b >= '0' && b <= '9'
		isSymbol := b == '-' || b == '_'
		if !isLower && !isUpper && !isDigit && !isSymbol {
			return false
		}
	}
	return true
}

// escapeDriveQueryLiteral escapes backslashes and single quotes for safe interpolation inside Drive v3 single-quoted query literals.
func escapeDriveQueryLiteral(value string) string {
	escaped := strings.ReplaceAll(value, `\`, `\\`)
	return strings.ReplaceAll(escaped, `'`, `\'`)
}
