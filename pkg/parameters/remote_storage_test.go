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
	"flag"
	"os"
	"testing"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/api/drive/v3"

	"github.com/GoogleCloudPlatform/khi/pkg/testutil"
)

// TestRemoteStorageParameters_Parse verifies default values, CLI flag overrides, and environment variable fallbacks.
func TestRemoteStorageParameters_Parse(t *testing.T) {
	testCases := []struct {
		name string
		args []string
		env  map[string]string
		want *RemoteStorageParameters
	}{
		// Uses disabled defaults when neither flags nor environment variables are set.
		{
			name: "default values",
			want: &RemoteStorageParameters{
				GoogleDriveFolderID:    testutil.P(""),
				GoogleDriveReadOnly:    testutil.P(false),
				GoogleDriveDisplayName: testutil.P(DefaultGoogleDriveDisplayName),
			},
		},
		// Parses flags from command-line arguments and normalizes Drive folder URLs.
		{
			name: "cli flags with folder URL",
			args: []string{
				"--google-drive-folder-id=https://drive.google.com/drive/u/0/folders/1AbC_dEf-90?usp=sharing",
				"--google-drive-read-only=true",
				"--google-drive-display-name=  Shared Archives  ",
			},
			want: &RemoteStorageParameters{
				GoogleDriveFolderID:    testutil.P("1AbC_dEf-90"),
				GoogleDriveReadOnly:    testutil.P(true),
				GoogleDriveDisplayName: testutil.P("Shared Archives"),
			},
		},
		// Falls back to KHI_GOOGLE_DRIVE_* environment variables when CLI flags are omitted.
		{
			name: "environment variable fallback",
			env: map[string]string{
				"KHI_GOOGLE_DRIVE_FOLDER_ID":    "drive://folder_123-XYZ",
				"KHI_GOOGLE_DRIVE_READ_ONLY":    "true",
				"KHI_GOOGLE_DRIVE_DISPLAY_NAME": "Team Drive",
			},
			want: &RemoteStorageParameters{
				GoogleDriveFolderID:    testutil.P("folder_123-XYZ"),
				GoogleDriveReadOnly:    testutil.P(true),
				GoogleDriveDisplayName: testutil.P("Team Drive"),
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			prepareFlagParsingTest(t)
			origArgs := os.Args
			origCommandLine := flag.CommandLine
			t.Cleanup(func() {
				os.Args = origArgs
				flag.CommandLine = origCommandLine
				ResetStore()
			})
			unsetEnvForTest(t, "KHI_GOOGLE_DRIVE_FOLDER_ID")
			unsetEnvForTest(t, "KHI_GOOGLE_DRIVE_READ_ONLY")
			unsetEnvForTest(t, "KHI_GOOGLE_DRIVE_DISPLAY_NAME")
			for key, value := range tc.env {
				t.Setenv(key, value)
			}
			os.Args = append([]string{origArgs[0]}, tc.args...)
			flag.CommandLine = flag.NewFlagSet(origArgs[0], flag.ContinueOnError)
			store := &RemoteStorageParameters{}
			ResetStore()
			AddStore(store)

			err := Parse()

			if err != nil {
				t.Fatalf("Parse() unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.want, store); diff != "" {
				t.Errorf("Parse() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestRemoteStorageParameters_PostProcess verifies folder ID normalization, display name fallback, and invalid input rejection.
func TestRemoteStorageParameters_PostProcess(t *testing.T) {
	testCases := []struct {
		name            string
		rootFolderID    string
		displayName     string
		wantFolderID    string
		wantDisplayName string
		wantErr         bool
	}{
		// Keeps empty root folder ID disabled and falls back to DefaultGoogleDriveDisplayName when display name is blank.
		{
			name:            "blank root folder and blank display name",
			rootFolderID:    "   ",
			displayName:     "  \t ",
			wantFolderID:    "",
			wantDisplayName: DefaultGoogleDriveDisplayName,
		},
		// Trims whitespace around a valid raw folder ID containing boundary alphanumeric and symbol characters.
		{
			name:            "trims valid raw folder ID",
			rootFolderID:    "  aAzZ09_-123  ",
			displayName:     "  Archive Drive  ",
			wantFolderID:    "aAzZ09_-123",
			wantDisplayName: "Archive Drive",
		},
		// Extracts folder ID from a standard Google Drive folders URL.
		{
			name:            "normalizes standard drive folders URL",
			rootFolderID:    "https://drive.google.com/drive/folders/Folder_01-ab/",
			displayName:     "Drive",
			wantFolderID:    "Folder_01-ab",
			wantDisplayName: "Drive",
		},
		// Extracts folder ID from a multi-account /drive/u/<N>/folders/<id> URL covering boundary digit 9.
		{
			name:            "normalizes multi-account drive folders URL",
			rootFolderID:    "https://drive.google.com/drive/u/19/folders/Folder_02?resourcekey=abc",
			displayName:     "Drive",
			wantFolderID:    "Folder_02",
			wantDisplayName: "Drive",
		},
		// Extracts folder ID from a top-level /u/<N>/open?id=<id> URL.
		{
			name:            "normalizes open query URL with user prefix",
			rootFolderID:    "https://drive.google.com/u/0/open?id=Folder_03",
			displayName:     "Drive",
			wantFolderID:    "Folder_03",
			wantDisplayName: "Drive",
		},
		// Extracts folder ID from a drive://<id>/ URI with trailing slash.
		{
			name:            "normalizes drive scheme URI with trailing slash",
			rootFolderID:    "DRIVE://Folder_04/",
			displayName:     "Drive",
			wantFolderID:    "Folder_04",
			wantDisplayName: "Drive",
		},
		// Rejects raw folder IDs containing embedded whitespace.
		{
			name:         "rejects raw folder ID with whitespace",
			rootFolderID: "folder with spaces",
			displayName:  "Drive",
			wantErr:      true,
		},
		// Rejects raw folder IDs containing disallowed punctuation characters.
		{
			name:         "rejects raw folder ID with invalid characters",
			rootFolderID: "folder'quote",
			displayName:  "Drive",
			wantErr:      true,
		},
		// Rejects non-HTTPS web URLs.
		{
			name:         "rejects http scheme URL",
			rootFolderID: "http://drive.google.com/drive/folders/Folder_01",
			displayName:  "Drive",
			wantErr:      true,
		},
		// Rejects URLs pointing to non-Google-Drive hosts.
		{
			name:         "rejects non-google-drive host",
			rootFolderID: "https://example.com/drive/folders/Folder_01",
			displayName:  "Drive",
			wantErr:      true,
		},
		// Rejects Google Drive URLs containing explicit ports or userinfo.
		{
			name:         "rejects google drive URL with port",
			rootFolderID: "https://drive.google.com:8443/drive/folders/Folder_01",
			displayName:  "Drive",
			wantErr:      true,
		},
		// Rejects Google Drive URLs containing userinfo.
		{
			name:         "rejects google drive URL with userinfo",
			rootFolderID: "https://user@drive.google.com/drive/folders/Folder_01",
			displayName:  "Drive",
			wantErr:      true,
		},
		// Rejects Google Drive file URLs when a folder URL is required.
		{
			name:         "rejects file URL path",
			rootFolderID: "https://drive.google.com/file/d/File_01/view",
			displayName:  "Drive",
			wantErr:      true,
		},
		// Rejects drive folders URLs with extra trailing path segments.
		{
			name:         "rejects extra path segments after folder ID",
			rootFolderID: "https://drive.google.com/drive/folders/Folder_01/extra",
			displayName:  "Drive",
			wantErr:      true,
		},
		// Rejects drive folders URLs with a non-numeric /u/ segment.
		{
			name:         "rejects non-numeric user prefix",
			rootFolderID: "https://drive.google.com/drive/u/admin/folders/Folder_01",
			displayName:  "Drive",
			wantErr:      true,
		},
		// Rejects empty path on drive.google.com.
		{
			name:         "rejects root drive.google.com URL without folder",
			rootFolderID: "https://drive.google.com/",
			displayName:  "Drive",
			wantErr:      true,
		},
		// Rejects open?id= URLs with an empty or malformed ID.
		{
			name:         "rejects open URL with empty ID",
			rootFolderID: "https://drive.google.com/open?id=",
			displayName:  "Drive",
			wantErr:      true,
		},
		// Rejects drive:// URIs with extra path segments.
		{
			name:         "rejects drive URI with path",
			rootFolderID: "drive://Folder_01/nested",
			displayName:  "Drive",
			wantErr:      true,
		},
		// Rejects drive:// URIs with query parameters.
		{
			name:         "rejects drive URI with query",
			rootFolderID: "drive://Folder_01?foo=bar",
			displayName:  "Drive",
			wantErr:      true,
		},
		// Rejects drive:// URIs with userinfo.
		{
			name:         "rejects drive URI with userinfo",
			rootFolderID: "drive://user@Folder_01",
			displayName:  "Drive",
			wantErr:      true,
		},
		// Rejects drive:// URIs with port.
		{
			name:         "rejects drive URI with port",
			rootFolderID: "drive://Folder_01:443",
			displayName:  "Drive",
			wantErr:      true,
		},
		// Rejects drive:// URIs with empty host.
		{
			name:         "rejects drive URI with empty host",
			rootFolderID: "drive://",
			displayName:  "Drive",
			wantErr:      true,
		},
		// Rejects unparseable URL strings containing control bytes.
		{
			name:         "rejects malformed URL syntax",
			rootFolderID: "https://drive.google.com/drive/folders/\x7f",
			displayName:  "Drive",
			wantErr:      true,
		},
		// Rejects reserved Drive root alias to prevent exposing the entire My Drive root.
		{
			name:         "rejects reserved root alias",
			rootFolderID: "ROOT",
			displayName:  "Drive",
			wantErr:      true,
		},
		// Rejects reserved appDataFolder alias passed via Drive folders URL.
		{
			name:         "rejects reserved appDataFolder alias via URL",
			rootFolderID: "https://drive.google.com/drive/folders/appDataFolder",
			displayName:  "Drive",
			wantErr:      true,
		},
		// Rejects reserved appData alias passed via drive:// URI.
		{
			name:         "rejects reserved appData alias via drive scheme",
			rootFolderID: "drive://appData",
			displayName:  "Drive",
			wantErr:      true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			store := &RemoteStorageParameters{
				GoogleDriveFolderID:    testutil.P(tc.rootFolderID),
				GoogleDriveReadOnly:    testutil.P(false),
				GoogleDriveDisplayName: testutil.P(tc.displayName),
			}

			err := store.PostProcess()

			if (err != nil) != tc.wantErr {
				t.Fatalf("PostProcess() error = %v, wantErr = %v", err, tc.wantErr)
			}
			if tc.wantErr {
				return
			}
			if *store.GoogleDriveFolderID != tc.wantFolderID {
				t.Errorf("GoogleDriveFolderID = %q, want %q", *store.GoogleDriveFolderID, tc.wantFolderID)
			}
			if *store.GoogleDriveDisplayName != tc.wantDisplayName {
				t.Errorf("GoogleDriveDisplayName = %q, want %q", *store.GoogleDriveDisplayName, tc.wantDisplayName)
			}
		})
	}
}

// TestRemoteStorageParameters_EnabledAndScope verifies GoogleDriveEnabled and GoogleDriveOAuthScope across disabled, read-write, and read-only states.
func TestRemoteStorageParameters_EnabledAndScope(t *testing.T) {
	testCases := []struct {
		name        string
		params      *RemoteStorageParameters
		wantEnabled bool
		wantScope   string
	}{
		// Reports disabled and empty scope when pointer fields are nil.
		{
			name:        "nil fields",
			params:      &RemoteStorageParameters{},
			wantEnabled: false,
			wantScope:   "",
		},
		// Reports disabled and empty scope when folder ID is blank whitespace.
		{
			name: "whitespace root folder ID",
			params: &RemoteStorageParameters{
				GoogleDriveFolderID: testutil.P("   "),
				GoogleDriveReadOnly: testutil.P(false),
			},
			wantEnabled: false,
			wantScope:   "",
		},
		// Reports enabled with full DriveScope when read-only is false.
		{
			name: "enabled read-write",
			params: &RemoteStorageParameters{
				GoogleDriveFolderID: testutil.P("folder-1"),
				GoogleDriveReadOnly: testutil.P(false),
			},
			wantEnabled: true,
			wantScope:   drive.DriveScope,
		},
		// Reports enabled with DriveScope when GoogleDriveReadOnly pointer is nil.
		{
			name: "enabled with nil read-only flag",
			params: &RemoteStorageParameters{
				GoogleDriveFolderID: testutil.P("folder-1"),
			},
			wantEnabled: true,
			wantScope:   drive.DriveScope,
		},
		// Reports enabled with DriveReadonlyScope when read-only is true.
		{
			name: "enabled read-only",
			params: &RemoteStorageParameters{
				GoogleDriveFolderID: testutil.P("folder-1"),
				GoogleDriveReadOnly: testutil.P(true),
			},
			wantEnabled: true,
			wantScope:   drive.DriveReadonlyScope,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			gotEnabled := tc.params.GoogleDriveEnabled()
			gotScope := tc.params.GoogleDriveOAuthScope()

			if gotEnabled != tc.wantEnabled {
				t.Errorf("GoogleDriveEnabled() = %v, want %v", gotEnabled, tc.wantEnabled)
			}
			if gotScope != tc.wantScope {
				t.Errorf("GoogleDriveOAuthScope() = %q, want %q", gotScope, tc.wantScope)
			}
		})
	}
}

// TestStripDriveUserPrefix verifies stripping of a bare two-segment /u/<N> prefix as well as longer paths.
func TestStripDriveUserPrefix(t *testing.T) {
	testCases := []struct {
		name     string
		segments []string
		want     []string
	}{
		// Strips a two-segment u/<N> prefix completely to an empty slice.
		{
			name:     "exact two-segment user prefix",
			segments: []string{"u", "0"},
			want:     []string{},
		},
		// Leaves non-user paths unchanged.
		{
			name:     "non-user prefix preserved",
			segments: []string{"drive", "folders"},
			want:     []string{"drive", "folders"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := stripDriveUserPrefix(tc.segments)

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("stripDriveUserPrefix() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestParseGoogleDriveURI verifies parsing of all supported Google Drive file and folder URI formats and rejection of invalid inputs.
func TestParseGoogleDriveURI(t *testing.T) {
	testCases := []struct {
		name    string
		rawURI  string
		wantID  string
		wantErr bool
	}{
		// Parses a standard drive://<id> URI.
		{
			name:   "drive scheme URI",
			rawURI: "  DRIVE://aAzZ09_-1/  ",
			wantID: "aAzZ09_-1",
		},
		// Parses /file/d/<id>/view URLs with query parameters.
		{
			name:   "file view URL",
			rawURI: "https://drive.google.com/file/d/1FileId_abc-123/view?usp=sharing",
			wantID: "1FileId_abc-123",
		},
		// Parses /file/d/<id> URLs without trailing action segments.
		{
			name:   "file URL without action",
			rawURI: "https://drive.google.com/file/d/1FileId_noAction",
			wantID: "1FileId_noAction",
		},
		// Parses account-scoped /file/u/<N>/d/<id>/view URLs.
		{
			name:   "file URL with account prefix",
			rawURI: "https://drive.google.com/file/u/0/d/1FileId_acct/view",
			wantID: "1FileId_acct",
		},
		// Parses /uc?id=<id> download URLs.
		{
			name:   "uc download URL",
			rawURI: "https://drive.google.com/uc?export=download&id=1UcId_77",
			wantID: "1UcId_77",
		},
		// Parses /open?id=<id> URLs.
		{
			name:   "open query URL",
			rawURI: "https://drive.google.com/open?id=1OpenId_99",
			wantID: "1OpenId_99",
		},
		// Parses /drive/folders/<id> URLs.
		{
			name:   "drive folders URL",
			rawURI: "https://drive.google.com/drive/folders/1Folder_10",
			wantID: "1Folder_10",
		},
		// Rejects empty or whitespace-only URIs.
		{
			name:    "empty URI",
			rawURI:  "   ",
			wantErr: true,
		},
		// Rejects bare IDs without a URI scheme.
		{
			name:    "bare ID without scheme",
			rawURI:  "1FileId_abc-123",
			wantErr: true,
		},
		// Rejects /uc URLs with extra path segments.
		{
			name:    "uc URL with extra path segment",
			rawURI:  "https://drive.google.com/uc/extra?id=1UcId_77",
			wantErr: true,
		},
		// Rejects /file/d/<id> URLs with extra trailing segments.
		{
			name:    "file URL with extra trailing segments",
			rawURI:  "https://drive.google.com/file/d/1FileId/view/extra",
			wantErr: true,
		},
		// Rejects /file/<other>/<id> URLs missing the /d/ marker segment.
		{
			name:    "file URL without d segment",
			rawURI:  "https://drive.google.com/file/x/1FileId",
			wantErr: true,
		},
		// Rejects URIs whose extracted ID contains disallowed characters.
		{
			name:    "invalid extracted ID",
			rawURI:  "https://drive.google.com/uc?id=bad!id",
			wantErr: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseGoogleDriveURI(tc.rawURI)

			if (err != nil) != tc.wantErr {
				t.Fatalf("ParseGoogleDriveURI(%q) error = %v, wantErr = %v", tc.rawURI, err, tc.wantErr)
			}
			if !tc.wantErr && got != tc.wantID {
				t.Errorf("ParseGoogleDriveURI(%q) = %q, want %q", tc.rawURI, got, tc.wantID)
			}
		})
	}
}
