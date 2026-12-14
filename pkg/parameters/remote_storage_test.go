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
		// Parses flags from command-line arguments and trims whitespace around folder ID and display name.
		{
			name: "cli flags with raw folder ID",
			args: []string{
				"--google-drive-folder-id=  1AbC_dEf-90  ",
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
				"KHI_GOOGLE_DRIVE_FOLDER_ID":    "folder_123-XYZ",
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

// TestRemoteStorageParameters_PostProcess verifies folder ID validation, display name fallback, and invalid or reserved input rejection.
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
		// Rejects full Google Drive URLs because --google-drive-folder-id accepts only raw folder IDs.
		{
			name:         "rejects Google Drive URL",
			rootFolderID: "https://drive.google.com/drive/folders/Folder_01",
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
		// Rejects reserved appDataFolder alias.
		{
			name:         "rejects reserved appDataFolder alias",
			rootFolderID: "appDataFolder",
			displayName:  "Drive",
			wantErr:      true,
		},
		// Rejects reserved appData alias.
		{
			name:         "rejects reserved appData alias",
			rootFolderID: "appData",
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
