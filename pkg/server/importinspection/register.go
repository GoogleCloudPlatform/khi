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
	"fmt"
	"os"
	"path/filepath"

	"github.com/GoogleCloudPlatform/khi/pkg/common/idgenerator"
	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

// ErrInvalidKHIFile is returned when a temporary archive fails KHI structure or metadata validation.
var ErrInvalidKHIFile = errors.New("invalid KHI file")

// RegisterKHIFile validates a temporary .khi archive, moves it into destinationDir under a generated inspection ID,
// removes any stale trigram index files, and registers the imported inspection in inspectionServer.
func RegisterKHIFile(
	inspectionServer *coreinspection.InspectionTaskServer,
	tempFilePath string,
	destinationDir string,
	idGen idgenerator.IDGenerator,
) (*FinalizedImport, error) {
	header, metadataMap, err := ValidateAndExtractMetadata(tempFilePath)
	if err != nil {
		_ = os.Remove(tempFilePath)
		return nil, fmt.Errorf("%w: %w", ErrInvalidKHIFile, err)
	}

	inspectionID := idGen.Generate()
	destinationPath := filepath.Join(destinationDir, inspectionID+".khi")
	if err := os.Rename(tempFilePath, destinationPath); err != nil {
		_ = os.Remove(tempFilePath)
		return nil, fmt.Errorf("failed to persist inspection file: %w", err)
	}

	// Remove any stale trigram index artifacts from an earlier inspection sharing this ID.
	_ = os.Remove(filepath.Join(destinationDir, inspectionID+".trigram"))
	_ = os.Remove(filepath.Join(destinationDir, inspectionID+".trigram.tmp"))

	store := inspectioncore.NewFileSystemInspectionResultRepository(destinationPath)
	fileSize, err := store.GetInspectionResultSizeInBytes()
	if err != nil {
		_ = os.Remove(destinationPath)
		return nil, fmt.Errorf("failed to obtain final inspection file size: %w", err)
	}
	header.FileSize = fileSize

	inspectionServer.RegisterImportedInspection(inspectionID, store, metadataMap)

	return &FinalizedImport{
		InspectionID:   inspectionID,
		InspectionName: header.InspectionName,
		FileSize:       int64(fileSize),
	}, nil
}
