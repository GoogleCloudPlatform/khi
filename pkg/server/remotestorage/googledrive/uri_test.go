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
	"errors"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/server/remotestorage"
)

// TestParseDriveURI verifies parsing of supported Google Drive URI formats and rejection of invalid hosts, schemes, paths, and IDs.
func TestParseDriveURI(t *testing.T) {
	testCases := []struct {
		name    string
		rawURI  string
		wantID  string
		wantErr error
	}{
		// Extracts file ID from drive://<id> URI.
		{
			name:   "drive scheme URI",
			rawURI: "drive://1AbC_dEf-90",
			wantID: "1AbC_dEf-90",
		},
		// Extracts file ID from uppercase DRIVE://<id>/ URI with surrounding whitespace and trailing slash.
		{
			name:   "drive scheme URI with trailing slash and whitespace",
			rawURI: "  DRIVE://aAzZ09_-1/  ",
			wantID: "aAzZ09_-1",
		},
		// Extracts file ID from standard /file/d/<id>/view URL with query parameters.
		{
			name:   "file view URL",
			rawURI: "https://drive.google.com/file/d/1FileId_abc-123/view?usp=sharing",
			wantID: "1FileId_abc-123",
		},
		// Extracts file ID from /file/d/<id> URL without trailing action segment.
		{
			name:   "file URL without action",
			rawURI: "https://drive.google.com/file/d/1FileId_noAction",
			wantID: "1FileId_noAction",
		},
		// Extracts file ID from account-scoped /file/u/<N>/d/<id>/view URL.
		{
			name:   "file URL with account prefix after file",
			rawURI: "https://drive.google.com/file/u/0/d/1FileId_acct/view",
			wantID: "1FileId_acct",
		},
		// Extracts file ID from top-level account-scoped /u/<N>/file/d/<id>/edit URL.
		{
			name:   "file URL with leading account prefix",
			rawURI: "https://drive.google.com/u/2/file/d/1FileId_leadingAcct/edit",
			wantID: "1FileId_leadingAcct",
		},
		// Extracts file ID from /open?id=<id> URL.
		{
			name:   "open query URL",
			rawURI: "https://drive.google.com/open?id=1OpenId_99",
			wantID: "1OpenId_99",
		},
		// Extracts file ID from /uc?export=download&id=<id> URL.
		{
			name:   "uc download query URL",
			rawURI: "https://drive.google.com/uc?export=download&id=1UcId_77",
			wantID: "1UcId_77",
		},
		// Extracts file ID from account-scoped /u/<N>/uc?id=<id> URL.
		{
			name:   "uc query URL with account prefix",
			rawURI: "https://drive.google.com/u/1/uc?id=1UcAcct_88",
			wantID: "1UcAcct_88",
		},
		// Extracts folder ID from /drive/folders/<id> URL.
		{
			name:   "drive folders URL",
			rawURI: "https://drive.google.com/drive/folders/1Folder_10",
			wantID: "1Folder_10",
		},
		// Extracts folder ID from /drive/u/<N>/folders/<id> URL covering boundary digit 9.
		{
			name:   "drive folders URL with account prefix",
			rawURI: "https://drive.google.com/drive/u/9/folders/1Folder_11?usp=drive_link",
			wantID: "1Folder_11",
		},
		// Extracts folder ID from /u/<N>/drive/folders/<id> URL.
		{
			name:   "drive folders URL with leading account prefix",
			rawURI: "https://drive.google.com/u/0/drive/folders/1Folder_12",
			wantID: "1Folder_12",
		},
		// Rejects empty or whitespace-only URIs with ErrInvalidArgument.
		{
			name:    "empty URI",
			rawURI:  "   ",
			wantErr: remotestorage.ErrInvalidArgument,
		},
		// Rejects malformed URL syntax containing control characters.
		{
			name:    "invalid URL control character",
			rawURI:  "https://drive.google.com/file/d/\x7f/view",
			wantErr: remotestorage.ErrInvalidArgument,
		},
		// Rejects bare non-URI strings without a supported scheme.
		{
			name:    "bare ID without scheme",
			rawURI:  "1AbC_dEf-90",
			wantErr: remotestorage.ErrInvalidArgument,
		},
		// Rejects insecure http:// URLs.
		{
			name:    "http scheme rejected",
			rawURI:  "http://drive.google.com/file/d/1AbC_dEf-90/view",
			wantErr: remotestorage.ErrInvalidArgument,
		},
		// Rejects non-Google-Drive hosts.
		{
			name:    "non-google-drive host",
			rawURI:  "https://example.com/file/d/1AbC_dEf-90/view",
			wantErr: remotestorage.ErrInvalidArgument,
		},
		// Rejects host lookalikes that are not drive.google.com.
		{
			name:    "host suffix lookalike",
			rawURI:  "https://drive.google.com.evil.example/file/d/1AbC_dEf-90/view",
			wantErr: remotestorage.ErrInvalidArgument,
		},
		// Rejects drive.google.com URLs specifying a port.
		{
			name:    "https URL with port",
			rawURI:  "https://drive.google.com:8443/file/d/1AbC_dEf-90/view",
			wantErr: remotestorage.ErrInvalidArgument,
		},
		// Rejects drive.google.com URLs containing userinfo.
		{
			name:    "https URL with userinfo",
			rawURI:  "https://user@drive.google.com/file/d/1AbC_dEf-90/view",
			wantErr: remotestorage.ErrInvalidArgument,
		},
		// Rejects drive.google.com URLs without any path segments.
		{
			name:    "https URL with empty path",
			rawURI:  "https://drive.google.com/",
			wantErr: remotestorage.ErrInvalidArgument,
		},
		// Rejects /open URLs with extra path segments.
		{
			name:    "open URL with extra path segment",
			rawURI:  "https://drive.google.com/open/extra?id=1AbC",
			wantErr: remotestorage.ErrInvalidArgument,
		},
		// Rejects /open URLs missing the id query parameter.
		{
			name:    "open URL missing id parameter",
			rawURI:  "https://drive.google.com/open",
			wantErr: remotestorage.ErrInvalidArgument,
		},
		// Rejects /uc URLs containing malformed characters in the id query parameter.
		{
			name:    "uc URL with malformed id",
			rawURI:  "https://drive.google.com/uc?id=bad!id",
			wantErr: remotestorage.ErrInvalidArgument,
		},
		// Rejects /file/d/<id> URLs with too many path segments.
		{
			name:    "file URL with extra trailing segments",
			rawURI:  "https://drive.google.com/file/d/1AbC/view/extra",
			wantErr: remotestorage.ErrInvalidArgument,
		},
		// Rejects /drive/folders URLs with non-numeric /u/ account index.
		{
			name:    "non-numeric account index",
			rawURI:  "https://drive.google.com/drive/u/abc/folders/1Folder",
			wantErr: remotestorage.ErrInvalidArgument,
		},
		// Rejects unsupported Google Drive paths such as /drive/my-drive.
		{
			name:    "unsupported drive path",
			rawURI:  "https://drive.google.com/drive/my-drive",
			wantErr: remotestorage.ErrInvalidArgument,
		},
		// Rejects two-segment /drive/<other>/<id> paths that do not target folders.
		{
			name:    "unsupported two-segment drive path",
			rawURI:  "https://drive.google.com/drive/shared/1Folder",
			wantErr: remotestorage.ErrInvalidArgument,
		},
		// Rejects /drive/folders/<id> URLs with extra trailing path segments.
		{
			name:    "drive folders URL with extra trailing segment",
			rawURI:  "https://drive.google.com/drive/folders/1Folder/extra",
			wantErr: remotestorage.ErrInvalidArgument,
		},
		// Rejects drive:// URIs with userinfo.
		{
			name:    "drive URI with userinfo",
			rawURI:  "drive://user@1AbC",
			wantErr: remotestorage.ErrInvalidArgument,
		},
		// Rejects drive:// URIs with empty host ID.
		{
			name:    "drive URI missing ID",
			rawURI:  "drive://",
			wantErr: remotestorage.ErrInvalidArgument,
		},
		// Rejects drive:// URIs with extra path segments.
		{
			name:    "drive URI with path",
			rawURI:  "drive://1AbC/nested",
			wantErr: remotestorage.ErrInvalidArgument,
		},
		// Rejects drive:// URIs with query parameters.
		{
			name:    "drive URI with query",
			rawURI:  "drive://1AbC?foo=bar",
			wantErr: remotestorage.ErrInvalidArgument,
		},
		// Rejects drive:// URIs with port.
		{
			name:    "drive URI with port",
			rawURI:  "drive://1AbC:443",
			wantErr: remotestorage.ErrInvalidArgument,
		},
		// Rejects drive:// URIs with invalid ID characters.
		{
			name:    "drive URI with invalid ID character",
			rawURI:  "drive://bad.id",
			wantErr: remotestorage.ErrInvalidArgument,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseDriveURI(tc.rawURI)

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("ParseDriveURI(%q) error = %v, want %v", tc.rawURI, err, tc.wantErr)
			}
			if got != tc.wantID {
				t.Errorf("ParseDriveURI(%q) = %q, want %q", tc.rawURI, got, tc.wantID)
			}
		})
	}
}

// TestEscapeDriveQueryLiteral verifies escaping of backslashes and single quotes for Google Drive v3 query strings.
func TestEscapeDriveQueryLiteral(t *testing.T) {
	testCases := []struct {
		name  string
		input string
		want  string
	}{
		// Leaves plain alphanumeric filenames unchanged.
		{
			name:  "plain string",
			input: "cluster-prod_01.khi",
			want:  "cluster-prod_01.khi",
		},
		// Escapes single quotes inside query literals.
		{
			name:  "single quotes",
			input: "team's archive's.khi",
			want:  `team\'s archive\'s.khi`,
		},
		// Escapes backslashes before single quotes so literal backslash-quote sequences stay escaped.
		{
			name:  "backslashes and single quotes combined",
			input: `a\'b\c`,
			want:  `a\\\'b\\c`,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := escapeDriveQueryLiteral(tc.input)

			if got != tc.want {
				t.Errorf("escapeDriveQueryLiteral(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

// TestStripAccountIndexPrefix verifies stripping of a two-segment /u/<N> prefix.
func TestStripAccountIndexPrefix(t *testing.T) {
	testCases := []struct {
		name     string
		segments []string
		want     []string
	}{
		// Strips an exact two-segment u/<N> prefix to an empty slice.
		{
			name:     "exact two-segment account prefix",
			segments: []string{"u", "0"},
			want:     []string{},
		},
		// Leaves segments without a /u/<N> prefix unchanged.
		{
			name:     "non-account prefix preserved",
			segments: []string{"drive", "folders"},
			want:     []string{"drive", "folders"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := stripAccountIndexPrefix(tc.segments)

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("stripAccountIndexPrefix() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
