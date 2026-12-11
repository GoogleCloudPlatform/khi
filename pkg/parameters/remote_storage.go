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
	// GoogleDriveRootFolderID configures the root Google Drive folder ID or folder URL confining remote storage access.
	GoogleDriveRootFolderID *string
	// GoogleDriveReadOnly disables saving .khi archives and requests read-only Drive OAuth scope when true.
	GoogleDriveReadOnly *bool
	// GoogleDriveDisplayName configures the optional display name surfaced in ProviderInfo.DisplayName.
	GoogleDriveDisplayName *string
}

// Prepare registers remote storage command-line flags and environment variable fallbacks.
func (p *RemoteStorageParameters) Prepare() error {
	p.GoogleDriveRootFolderID = flag.String(
		"google-drive-root-folder-id",
		"",
		"Root Google Drive folder ID or folder URL for remote inspection storage. When non-empty, enables the built-in Google Drive provider.",
		"KHI_GOOGLE_DRIVE_ROOT_FOLDER_ID",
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

	normalizedFolderID, err := normalizeGoogleDriveRootFolderID(*p.GoogleDriveRootFolderID)
	if err != nil {
		return fmt.Errorf("invalid --google-drive-root-folder-id: %w", err)
	}
	*p.GoogleDriveRootFolderID = normalizedFolderID
	return nil
}

// GoogleDriveEnabled reports whether the built-in Google Drive remote storage provider is enabled.
func (p *RemoteStorageParameters) GoogleDriveEnabled() bool {
	return p.GoogleDriveRootFolderID != nil && strings.TrimSpace(*p.GoogleDriveRootFolderID) != ""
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

func normalizeGoogleDriveRootFolderID(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if strings.Contains(trimmed, "://") {
		folderID, err := extractFolderIDFromDriveURL(trimmed)
		if err != nil {
			return "", err
		}
		if !isValidGoogleDriveFolderID(folderID) {
			return "", fmt.Errorf("malformed Google Drive folder ID %q in URL", folderID)
		}
		return folderID, nil
	}
	if !isValidGoogleDriveFolderID(trimmed) {
		return "", fmt.Errorf("malformed Google Drive folder ID %q", trimmed)
	}
	return trimmed, nil
}

func extractFolderIDFromDriveURL(rawURL string) (string, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("failed to parse Google Drive folder URL: %w", err)
	}
	switch strings.ToLower(parsed.Scheme) {
	case "drive":
		return extractFolderIDFromDriveScheme(parsed)
	case "https":
		return extractFolderIDFromHTTPSFolderURL(parsed)
	default:
		return "", fmt.Errorf("unsupported Google Drive folder URL scheme %q", parsed.Scheme)
	}
}

func extractFolderIDFromDriveScheme(parsed *url.URL) (string, error) {
	if parsed.User != nil || parsed.Port() != "" || parsed.RawQuery != "" {
		return "", fmt.Errorf("malformed drive:// folder URI")
	}
	if parsed.Path != "" && parsed.Path != "/" {
		return "", fmt.Errorf("drive:// folder URI must not include path segments")
	}
	return parsed.Host, nil
}

func extractFolderIDFromHTTPSFolderURL(parsed *url.URL) (string, error) {
	if !strings.EqualFold(parsed.Hostname(), googleDriveHost) || parsed.Port() != "" || parsed.User != nil {
		return "", fmt.Errorf("unsupported Google Drive host %q", parsed.Host)
	}
	segments := stripDriveUserPrefix(splitTrimmedPathSegments(parsed.Path))
	if len(segments) == 0 {
		return "", fmt.Errorf("unsupported Google Drive folder URL path %q", parsed.Path)
	}
	switch segments[0] {
	case "open":
		if len(segments) == 1 {
			return parsed.Query().Get("id"), nil
		}
	case "drive":
		rest := stripDriveUserPrefix(segments[1:])
		if len(rest) == 2 && rest[0] == "folders" {
			return rest[1], nil
		}
	}
	return "", fmt.Errorf("unsupported Google Drive folder URL path %q", parsed.Path)
}

func splitTrimmedPathSegments(rawPath string) []string {
	trimmed := strings.Trim(rawPath, "/")
	if trimmed == "" {
		return nil
	}
	parts := strings.Split(trimmed, "/")
	segments := make([]string, 0, len(parts))
	for _, part := range parts {
		if part != "" {
			segments = append(segments, part)
		}
	}
	return segments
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

func isValidGoogleDriveFolderID(id string) bool {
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
