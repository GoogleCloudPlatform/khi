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

package importinspection

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/common/idgenerator"
	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// TestRegisterKHIFile_Success verifies archive validation, file move, stale trigram cleanup, size metadata update, and server registration.
func TestRegisterKHIFile_Success(t *testing.T) {
	destDir := t.TempDir()
	server, err := coreinspection.NewServer(&inspectioncore.IOConfig{DataDestination: destDir})
	if err != nil {
		t.Fatalf("coreinspection.NewServer() failed: %v", err)
	}
	data := createTestBinaryKHIBytes(t, "Cluster-Register")
	tempPath := filepath.Join(destDir, "download.khi.tmp")
	if err := os.WriteFile(tempPath, data, 0600); err != nil {
		t.Fatalf("os.WriteFile() failed: %v", err)
	}
	staleTrigram := filepath.Join(destDir, "inspection-imported-1.trigram")
	staleTrigramTmp := filepath.Join(destDir, "inspection-imported-1.trigram.tmp")
	if err := os.WriteFile(staleTrigram, []byte("stale"), 0600); err != nil {
		t.Fatalf("os.WriteFile(trigram) failed: %v", err)
	}
	if err := os.WriteFile(staleTrigramTmp, []byte("stale-tmp"), 0600); err != nil {
		t.Fatalf("os.WriteFile(trigram.tmp) failed: %v", err)
	}

	got, err := RegisterKHIFile(server, tempPath, destDir, idgenerator.NewPrefixIDGenerator("inspection-imported-"))

	if err != nil {
		t.Fatalf("RegisterKHIFile() unexpected error: %v", err)
	}
	want := &FinalizedImport{
		InspectionID:   "inspection-imported-1",
		InspectionName: "Cluster-Register",
		FileSize:       int64(len(data)),
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("RegisterKHIFile() mismatch (-want +got):\n%s", diff)
	}
	if _, statErr := os.Stat(tempPath); !os.IsNotExist(statErr) {
		t.Errorf("expected temp file %q to be absent, statErr=%v", tempPath, statErr)
	}
	if _, statErr := os.Stat(staleTrigram); !os.IsNotExist(statErr) {
		t.Errorf("expected stale trigram %q to be absent, statErr=%v", staleTrigram, statErr)
	}
	if _, statErr := os.Stat(staleTrigramTmp); !os.IsNotExist(statErr) {
		t.Errorf("expected stale trigram temp %q to be absent, statErr=%v", staleTrigramTmp, statErr)
	}
	if _, statErr := os.Stat(filepath.Join(destDir, got.InspectionID+".khi")); statErr != nil {
		t.Errorf("expected persisted .khi file to exist: %v", statErr)
	}
	header := requireHeaderMetadata(t, server, got.InspectionID)
	if header.FileSize != len(data) {
		t.Errorf("registered HeaderMetadata.FileSize = %d, want %d", header.FileSize, len(data))
	}
}

// TestRegisterKHIFile_Errors verifies temporary file cleanup and error classification on invalid payloads and persistence failures.
func TestRegisterKHIFile_Errors(t *testing.T) {
	testCases := []struct {
		name            string
		payload         func(t *testing.T) []byte
		targetSubdir    string
		wantInvalidFile bool
	}{
		// Rejects corrupt archive content with ErrInvalidKHIFile and removes the temporary file.
		{
			name: "rejects corrupt KHI payload and removes temp file",
			payload: func(t *testing.T) []byte {
				return []byte("not-a-khi-archive")
			},
			wantInvalidFile: true,
		},
		// Cleans up the temporary file and returns a non-validation error when renaming into a missing destination directory fails.
		{
			name: "returns persistence error and removes temp file when rename fails",
			payload: func(t *testing.T) []byte {
				return createTestBinaryKHIBytes(t, "Cluster-RenameFail")
			},
			targetSubdir:    "does-not-exist",
			wantInvalidFile: false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			destDir := t.TempDir()
			server, err := coreinspection.NewServer(&inspectioncore.IOConfig{DataDestination: destDir})
			if err != nil {
				t.Fatalf("coreinspection.NewServer() failed: %v", err)
			}
			tempPath := filepath.Join(destDir, "download.khi.tmp")
			if err := os.WriteFile(tempPath, tc.payload(t), 0600); err != nil {
				t.Fatalf("os.WriteFile() failed: %v", err)
			}
			targetDir := filepath.Join(destDir, tc.targetSubdir)

			_, err = RegisterKHIFile(server, tempPath, targetDir, idgenerator.NewPrefixIDGenerator("inspection-imported-"))

			if err == nil {
				t.Fatalf("RegisterKHIFile() expected error, got nil")
			}
			if errors.Is(err, ErrInvalidKHIFile) != tc.wantInvalidFile {
				t.Errorf("errors.Is(err, ErrInvalidKHIFile) = %v, want %v (err=%v)", errors.Is(err, ErrInvalidKHIFile), tc.wantInvalidFile, err)
			}
			if _, statErr := os.Stat(tempPath); !os.IsNotExist(statErr) {
				t.Errorf("expected file %q to be absent, statErr=%v", tempPath, statErr)
			}
		})
	}
}
