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
	"strings"

	"google.golang.org/api/drive/v3"

	"github.com/GoogleCloudPlatform/khi/pkg/common/flag"
)

// DefaultGoogleDriveDisplayName is the default human-readable name surfaced for the Google Drive remote storage provider.
const DefaultGoogleDriveDisplayName = "Google Drive"

// RemoteStorage holds the singleton instance of RemoteStorageParameters.
var RemoteStorage = &RemoteStorageParameters{}

var _ ParameterStore = (*RemoteStorageParameters)(nil)

// RemoteStorageParameters stores parameters for pluggable remote inspection storage backends.
type RemoteStorageParameters struct {
	// GoogleDriveFolderID configures the Google Drive folder ID confining remote storage read/write access.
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
		"Google Drive folder ID confining remote inspection storage read/write access to that folder and its descendants. When non-empty, enables the built-in Google Drive provider.",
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

func normalizeGoogleDriveFolderID(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if !isValidGoogleDriveID(trimmed) {
		return "", fmt.Errorf("malformed Google Drive folder ID %q", trimmed)
	}
	if IsReservedGoogleDriveFolderAlias(trimmed) {
		return "", fmt.Errorf("Google Drive folder ID %q is a reserved Drive alias; specify a concrete folder ID", trimmed)
	}
	return trimmed, nil
}

func isValidGoogleDriveID(id string) bool {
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
