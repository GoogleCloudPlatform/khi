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

package parameters

import (
	"fmt"
	"net/url"
	"strings"

	"google.golang.org/api/drive/v3"

	"github.com/GoogleCloudPlatform/khi/pkg/common/flag"
)

const (
	// DefaultGoogleDriveDisplayName is the default human-readable name surfaced for the Google Drive remote storage provider.
	DefaultGoogleDriveDisplayName = "Google Drive"

	googleDriveHost = "drive.google.com"
)

// RemoteStorage holds the singleton instance of RemoteStorageParameters.
var RemoteStorage = &RemoteStorageParameters{}

var _ ParameterStore = (*RemoteStorageParameters)(nil)

// RemoteStorageParameters stores parameters for pluggable remote inspection storage backends.
type RemoteStorageParameters struct {
	// GoogleDriveFolderID configures the Google Drive folder ID or folder URL confining remote storage read/write access.
	GoogleDriveFolderID *string
	// GoogleDriveReadOnly disables saving .khi archives and requests read-only Drive OAuth scope when true.
	GoogleDriveReadOnly *bool
	// GoogleDriveDisplayName configures the optional display name surfaced in ProviderInfo.DisplayName.
	GoogleDriveDisplayName *string
}

// Prepare registers remote storage command-line flags and environment variable fallbacks.
func (p *RemoteStorageParameters) Prepare() error {
	p.GoogleDriveFolderID = flag.String(
		"google-drive-folder-id",
		"",
		"Google Drive folder ID or folder URL confining remote inspection storage read/write access to that folder and its descendants. When non-empty, enables the built-in Google Drive provider.",
		"KHI_GOOGLE_DRIVE_FOLDER_ID",
	)
	p.GoogleDriveReadOnly = flag.Bool(
		"google-drive-read-only",
		false,
		"Disable saving .khi archives to Google Drive and request read-only Drive OAuth scope.",
		"KHI_GOOGLE_DRIVE_READ_ONLY",
	)
	p.GoogleDriveDisplayName = flag.String(
		"google-drive-display-name",
		DefaultGoogleDriveDisplayName,
		"Optional display name surfaced for the Google Drive remote storage provider.",
		"KHI_GOOGLE_DRIVE_DISPLAY_NAME",
	)
	return nil
}

// PostProcess normalizes and validates parsed remote storage parameters.
func (p *RemoteStorageParameters) PostProcess() error {
	displayName := strings.TrimSpace(*p.GoogleDriveDisplayName)
	if displayName == "" {
		displayName = DefaultGoogleDriveDisplayName
	}
	*p.GoogleDriveDisplayName = displayName

	normalizedFolderID, err := normalizeGoogleDriveFolderID(*p.GoogleDriveFolderID)
	if err != nil {
		return fmt.Errorf("invalid --google-drive-folder-id: %w", err)
	}
	*p.GoogleDriveFolderID = normalizedFolderID
	return nil
}

// GoogleDriveEnabled reports whether the built-in Google Drive remote storage provider is enabled.
func (p *RemoteStorageParameters) GoogleDriveEnabled() bool {
	return p.GoogleDriveFolderID != nil && strings.TrimSpace(*p.GoogleDriveFolderID) != ""
}

// GoogleDriveOAuthScope returns the Google Drive OAuth 2.0 scope required for the active configuration,
// or an empty string when Google Drive remote storage is disabled.
func (p *RemoteStorageParameters) GoogleDriveOAuthScope() string {
	if !p.GoogleDriveEnabled() {
		return ""
	}
	if p.GoogleDriveReadOnly != nil && *p.GoogleDriveReadOnly {
		return drive.DriveReadonlyScope
	}
	return drive.DriveScope
}

// IsReservedGoogleDriveFolderAlias reports whether id matches a reserved Google Drive virtual folder alias
// such as "root", "appDataFolder", or "appData" that must not be used as a confinement root.
func IsReservedGoogleDriveFolderAlias(id string) bool {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "root", "appdatafolder", "appdata":
		return true
	default:
		return false
	}
}

// ParseGoogleDriveURI parses a Google Drive file or folder URI and returns its validated Drive identifier.
// Supported forms are drive://<id>, https://drive.google.com/file/d/<id>[/<action>],
// https://drive.google.com/open?id=<id>, https://drive.google.com/uc?id=<id>,
// https://drive.google.com/drive/folders/<id>, and their /u/<N>/ account-scoped variants.
func ParseGoogleDriveURI(rawURI string) (string, error) {
	trimmed := strings.TrimSpace(rawURI)
	if trimmed == "" {
		return "", fmt.Errorf("Google Drive URI must not be empty")
	}
	return parseGoogleDriveURL(trimmed, true)
}

func normalizeGoogleDriveFolderID(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	var id string
	if strings.Contains(trimmed, "://") {
		parsedID, err := parseGoogleDriveURL(trimmed, false)
		if err != nil {
			return "", err
		}
		id = parsedID
	} else {
		if !isValidGoogleDriveID(trimmed) {
			return "", fmt.Errorf("malformed Google Drive folder ID %q", trimmed)
		}
		id = trimmed
	}
	if IsReservedGoogleDriveFolderAlias(id) {
		return "", fmt.Errorf("Google Drive folder ID %q is a reserved Drive alias; specify a concrete folder ID", id)
	}
	return id, nil
}

func parseGoogleDriveURL(rawURL string, allowFilePaths bool) (string, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("failed to parse Google Drive URL: %w", err)
	}
	var id string
	switch strings.ToLower(parsed.Scheme) {
	case "drive":
		id, err = extractIDFromDriveScheme(parsed)
	case "https":
		id, err = extractIDFromHTTPSDriveURL(parsed, allowFilePaths)
	default:
		return "", fmt.Errorf("unsupported Google Drive URL scheme %q", parsed.Scheme)
	}
	if err != nil {
		return "", err
	}
	if !isValidGoogleDriveID(id) {
		return "", fmt.Errorf("invalid Google Drive ID %q", id)
	}
	return id, nil
}

func extractIDFromDriveScheme(parsed *url.URL) (string, error) {
	if parsed.User != nil || parsed.Port() != "" || parsed.RawQuery != "" {
		return "", fmt.Errorf("malformed drive:// URI")
	}
	if parsed.Path != "" && parsed.Path != "/" {
		return "", fmt.Errorf("drive:// URI must not include path segments")
	}
	return parsed.Host, nil
}

func extractIDFromHTTPSDriveURL(parsed *url.URL, allowFilePaths bool) (string, error) {
	if !strings.EqualFold(parsed.Hostname(), googleDriveHost) || parsed.Port() != "" || parsed.User != nil {
		return "", fmt.Errorf("unsupported Google Drive host %q", parsed.Host)
	}
	segments := stripDriveUserPrefix(splitTrimmedPathSegments(parsed.Path))
	if len(segments) == 0 {
		return "", fmt.Errorf("unsupported Google Drive URL path %q", parsed.Path)
	}
	return extractIDFromDrivePathSegments(segments, parsed.Query(), parsed.Path, allowFilePaths)
}

func extractIDFromDrivePathSegments(segments []string, query url.Values, rawPath string, allowFilePaths bool) (string, error) {
	switch segments[0] {
	case "open":
		if len(segments) == 1 {
			return query.Get("id"), nil
		}
	case "uc":
		if allowFilePaths && len(segments) == 1 {
			return query.Get("id"), nil
		}
	case "file":
		if allowFilePaths {
			return extractFilePathID(segments[1:], rawPath)
		}
	case "drive":
		rest := stripDriveUserPrefix(segments[1:])
		if len(rest) == 2 && rest[0] == "folders" {
			return rest[1], nil
		}
	}
	return "", fmt.Errorf("unsupported Google Drive URL path %q", rawPath)
}

func extractFilePathID(tail []string, rawPath string) (string, error) {
	rest := stripDriveUserPrefix(tail)
	if (len(rest) == 2 || len(rest) == 3) && rest[0] == "d" {
		return rest[1], nil
	}
	return "", fmt.Errorf("unsupported Google Drive URL path %q", rawPath)
}

func splitTrimmedPathSegments(rawPath string) []string {
	return strings.FieldsFunc(rawPath, func(r rune) bool {
		return r == '/'
	})
}

func stripDriveUserPrefix(segments []string) []string {
	if len(segments) >= 2 && segments[0] == "u" && isASCIIDigits(segments[1]) {
		return segments[2:]
	}
	return segments
}

func isASCIIDigits(value string) bool {
	for i := range len(value) {
		if value[i] < '0' || value[i] > '9' {
			return false
		}
	}
	return true
}

func isValidGoogleDriveID(id string) bool {
	if id == "" {
		return false
	}
	for i := range len(id) {
		b := id[i]
		isLower := b >= 'a' && b <= 'z'
		isUpper := b >= 'A' && b <= 'Z'
		isDigit := b >= '0' && b <= '9'
		isPunct := b == '-' || b == '_'
		if !isLower && !isUpper && !isDigit && !isPunct {
			return false
		}
	}
	return true
}
