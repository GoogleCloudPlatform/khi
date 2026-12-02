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
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"google.golang.org/protobuf/proto"

	coreinspection "github.com/GoogleCloudPlatform/khi/pkg/core/inspection"
	inspectionmetadata "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/metadata"
	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/server/chunkedupload"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/inspectioncore"
)

type uploadChunk struct {
	offset int64
	data   []byte
}

// TestImportSessionManager_Lifecycle verifies sequential chunked upload, completion, persistence, and server registration.
func TestImportSessionManager_Lifecycle(t *testing.T) {
	testCases := []struct {
		name               string
		chunkSize          int
		inspectionName     string
		wantInspectionName string
	}{
		// Uploads a valid KHI file in two sequential chunks and verifies persisted file, completion result, and registered runner metadata.
		{
			name:               "successfully uploads file sequentially in 2 chunks and completes registration",
			chunkSize:          16,
			inspectionName:     "Inspection-123",
			wantInspectionName: "Inspection-123",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			manager, server, destDir := newTestImportManager(t)
			data := createTestBinaryKHIBytes(t, tc.inspectionName)
			session, err := manager.StartSession("test.khi", int64(len(data)))
			if err != nil {
				t.Fatalf("StartSession failed: %v", err)
			}
			chunk1 := data[:tc.chunkSize]
			chunk2 := data[tc.chunkSize:]

			n1, err1 := manager.WriteChunk(session.Token, 0, chunk1)
			n2, err2 := manager.WriteChunk(session.Token, int64(len(chunk1)), chunk2)
			result, err := manager.CompleteSession(session.Token)

			if writeErr := errors.Join(err1, err2); writeErr != nil {
				t.Fatalf("WriteChunk failed: %v", writeErr)
			}
			gotChunkTotals := [2]int64{n1, n2}
			wantChunkTotals := [2]int64{int64(len(chunk1)), int64(len(data))}
			if gotChunkTotals != wantChunkTotals {
				t.Errorf("WriteChunk totals = %v, want %v", gotChunkTotals, wantChunkTotals)
			}
			if err != nil {
				t.Fatalf("CompleteSession failed: %v", err)
			}
			if result.InspectionID == "" {
				t.Errorf("InspectionID should not be empty")
			}
			if result.InspectionName != tc.wantInspectionName {
				t.Errorf("InspectionName = %q, want %q", result.InspectionName, tc.wantInspectionName)
			}
			if result.FileSize != int64(len(data)) {
				t.Errorf("FileSize = %d, want %d", result.FileSize, int64(len(data)))
			}
			if _, err := os.Stat(filepath.Join(destDir, result.InspectionID+".khi")); err != nil {
				t.Errorf("persisted KHI file missing: %v", err)
			}
			header := requireHeaderMetadata(t, server, result.InspectionID)
			if header.FileSize != len(data) {
				t.Errorf("registered HeaderMetadata.FileSize = %d, want %d", header.FileSize, len(data))
			}
			if !server.GetInspection(result.InspectionID).Started() {
				t.Errorf("runner.Started() should be true")
			}
		})
	}
}

// TestImportSessionManager_ParallelAndOutOfOrder verifies out-of-order and concurrent chunk uploads complete with intact metadata.
func TestImportSessionManager_ParallelAndOutOfOrder(t *testing.T) {
	testCases := []struct {
		name               string
		inspectionName     string
		chunkSize          int
		upload             func(manager *ImportSessionManager, token string, chunks []uploadChunk) error
		wantInspectionName string
	}{
		// Uploads chunks in reverse offset order and verifies reassembly during completion.
		{
			name:               "uploads chunks out of order",
			inspectionName:     "Cluster-OutOfOrder",
			chunkSize:          10,
			upload:             uploadChunksReverse,
			wantInspectionName: "Cluster-OutOfOrder",
		},
		// Uploads disjoint chunks concurrently from separate goroutines and verifies completion succeeds.
		{
			name:               "uploads chunks concurrently in parallel goroutines",
			inspectionName:     "Cluster-Concurrent",
			chunkSize:          8,
			upload:             uploadChunksConcurrent,
			wantInspectionName: "Cluster-Concurrent",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			manager, _, _ := newTestImportManager(t)
			data := createTestBinaryKHIBytes(t, tc.inspectionName)
			session, err := manager.StartSession("test.khi", int64(len(data)))
			if err != nil {
				t.Fatalf("StartSession failed: %v", err)
			}
			chunks := splitIntoChunks(data, tc.chunkSize)

			if err := tc.upload(manager, session.Token, chunks); err != nil {
				t.Fatalf("chunk upload failed: %v", err)
			}
			result, err := manager.CompleteSession(session.Token)

			if err != nil {
				t.Fatalf("CompleteSession failed: %v", err)
			}
			if result.InspectionName != tc.wantInspectionName {
				t.Errorf("InspectionName = %q, want %q", result.InspectionName, tc.wantInspectionName)
			}
		})
	}
}

// TestImportSessionManager_Errors verifies error handling and temporary file cleanup across invalid session operations.
func TestImportSessionManager_Errors(t *testing.T) {
	testCases := []struct {
		name      string
		run       func(t *testing.T, manager *ImportSessionManager) (removedPath string, err error)
		wantErrIs error
	}{
		// Rejects starting a session when the total file size is zero or negative.
		{
			name: "start session with non-positive total size",
			run: func(t *testing.T, manager *ImportSessionManager) (string, error) {
				_, err := manager.StartSession("test.khi", 0)
				return "", err
			},
			wantErrIs: ErrInvalidTotalSize,
		},
		// Rejects chunk writes targeting an unknown session token.
		{
			name: "write chunk with non-existent token",
			run: func(t *testing.T, manager *ImportSessionManager) (string, error) {
				_, err := manager.WriteChunk("non-existent-token", 0, []byte("data"))
				return "", err
			},
			wantErrIs: ErrSessionNotFound,
		},
		// Rejects chunk writes with an empty byte slice.
		{
			name: "write chunk with empty data",
			run: func(t *testing.T, manager *ImportSessionManager) (string, error) {
				session := mustStartSession(t, manager, "test.khi", 100)
				_, err := manager.WriteChunk(session.Token, 0, []byte{})
				return "", err
			},
			wantErrIs: ErrEmptyChunkData,
		},
		// Rejects chunk writes with a negative byte offset.
		{
			name: "write chunk with negative offset",
			run: func(t *testing.T, manager *ImportSessionManager) (string, error) {
				session := mustStartSession(t, manager, "test.khi", 100)
				_, err := manager.WriteChunk(session.Token, -1, []byte("data"))
				return "", err
			},
			wantErrIs: ErrInvalidOffset,
		},
		// Rejects chunk writes whose offset exceeds the declared total size.
		{
			name: "write chunk with offset exceeding total size",
			run: func(t *testing.T, manager *ImportSessionManager) (string, error) {
				session := mustStartSession(t, manager, "test.khi", 100)
				_, err := manager.WriteChunk(session.Token, 101, []byte("data"))
				return "", err
			},
			wantErrIs: ErrInvalidOffset,
		},
		// Rejects chunk writes larger than the configured maximum chunk size.
		{
			name: "write chunk exceeding maximum size",
			run: func(t *testing.T, manager *ImportSessionManager) (string, error) {
				manager.chunkManager.Close()
				manager.chunkManager = chunkedupload.NewChunkSessionManager(t.TempDir(), chunkedupload.WithMaxChunkSize(10))
				session := mustStartSession(t, manager, "test.khi", 100)
				_, err := manager.WriteChunk(session.Token, 0, []byte("longer than 10 bytes"))
				return "", err
			},
			wantErrIs: ErrChunkSizeTooLarge,
		},
		// Fails completion when uploaded chunks do not cover the entire declared file size.
		{
			name: "complete session with missing chunks / gaps fails",
			run: func(t *testing.T, manager *ImportSessionManager) (string, error) {
				session := mustStartSession(t, manager, "test.khi", 100)
				// Upload byte 0-10, missing 10-100.
				mustWriteChunk(t, manager, session.Token, 0, []byte("0123456789"))
				_, err := manager.CompleteSession(session.Token)
				return "", err
			},
			wantErrIs: nil,
		},
		// Deletes the temporary upload file on abort and rejects a subsequent abort with ErrSessionNotFound.
		{
			name: "abort session cleans up temporary file",
			run: func(t *testing.T, manager *ImportSessionManager) (string, error) {
				session := mustStartSession(t, manager, "test.khi", 100)
				tempPath := session.TempFilePath
				if err := manager.AbortSession(session.Token); err != nil {
					t.Fatalf("AbortSession failed: %v", err)
				}
				return tempPath, manager.AbortSession(session.Token)
			},
			wantErrIs: ErrSessionNotFound,
		},
		// Returns ErrSessionNotFound when writing to an evicted session.
		{
			name: "session expired and cleaned up returns ErrSessionNotFound",
			run: func(t *testing.T, manager *ImportSessionManager) (string, error) {
				session := mustStartSession(t, manager, "test.khi", 100)
				if err := manager.chunkManager.Evict(session.Token); err != nil {
					t.Fatalf("Evict failed: %v", err)
				}
				_, err := manager.WriteChunk(session.Token, 0, []byte("data"))
				return "", err
			},
			wantErrIs: ErrSessionNotFound,
		},
		// Returns ErrSessionNotFound when completing a non-existent session token.
		{
			name: "complete session with unknown token",
			run: func(t *testing.T, manager *ImportSessionManager) (string, error) {
				_, err := manager.CompleteSession("non-existent-token")
				return "", err
			},
			wantErrIs: ErrSessionNotFound,
		},
		// Rejects corrupt non-KHI payloads during completion and removes the finalized temporary file.
		{
			name: "complete session with corrupt KHI payload removes temp file",
			run: func(t *testing.T, manager *ImportSessionManager) (string, error) {
				payload := []byte("NOT_A_VALID_KHI_FILE")
				session := mustStartSession(t, manager, "corrupt.khi", int64(len(payload)))
				mustWriteChunk(t, manager, session.Token, 0, payload)
				_, err := manager.CompleteSession(session.Token)
				return session.TempFilePath, err
			},
			wantErrIs: nil,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			manager, _, _ := newTestImportManager(t)

			removedPath, err := tc.run(t, manager)

			if tc.wantErrIs != nil {
				if !errors.Is(err, tc.wantErrIs) {
					t.Errorf("error mismatch: got %v, want error matching %v", err, tc.wantErrIs)
				}
			} else if err == nil {
				t.Errorf("expected error, got nil")
			}
			if removedPath != "" {
				if _, statErr := os.Stat(removedPath); !os.IsNotExist(statErr) {
					t.Errorf("temporary file was not deleted: %s (statErr=%v)", removedPath, statErr)
				}
			}
		})
	}
}

// TestImportSessionManager_SuggestedChunkSize verifies SuggestedChunkSize returns DefaultSuggestedChunkSize.
func TestImportSessionManager_SuggestedChunkSize(t *testing.T) {
	manager, _, _ := newTestImportManager(t)

	got := manager.SuggestedChunkSize()

	if got != DefaultSuggestedChunkSize {
		t.Errorf("SuggestedChunkSize() = %d, want %d", got, DefaultSuggestedChunkSize)
	}
}

// TestNewImportSessionManager_UploadDir verifies upload directory selection across explicit, empty, and nil IOConfig values.
func TestNewImportSessionManager_UploadDir(t *testing.T) {
	testCases := []struct {
		name       string
		makeConfig func(t *testing.T) (ioConfig *inspectioncore.IOConfig, wantDir string)
	}{
		// Uses DataDestination as the upload directory when explicitly configured.
		{
			name: "explicit DataDestination",
			makeConfig: func(t *testing.T) (*inspectioncore.IOConfig, string) {
				destDir := t.TempDir()
				return &inspectioncore.IOConfig{DataDestination: destDir}, destDir
			},
		},
		// Falls back to os.TempDir when DataDestination is empty.
		{
			name: "empty DataDestination falls back to os.TempDir",
			makeConfig: func(t *testing.T) (*inspectioncore.IOConfig, string) {
				return &inspectioncore.IOConfig{}, os.TempDir()
			},
		},
		// Falls back to os.TempDir when ioConfig is nil.
		{
			name: "nil ioConfig falls back to os.TempDir",
			makeConfig: func(t *testing.T) (*inspectioncore.IOConfig, string) {
				return nil, os.TempDir()
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			server, err := coreinspection.NewServer(&inspectioncore.IOConfig{})
			if err != nil {
				t.Fatalf("NewServer failed: %v", err)
			}
			ioConfig, wantDir := tc.makeConfig(t)
			manager := NewImportSessionManager(server, ioConfig)
			defer manager.Close()

			session, err := manager.StartSession("test.khi", 16)
			if err != nil {
				t.Fatalf("StartSession failed: %v", err)
			}
			gotDir := filepath.Dir(session.TempFilePath)
			if abortErr := manager.AbortSession(session.Token); abortErr != nil {
				t.Fatalf("AbortSession failed: %v", abortErr)
			}

			if gotDir != filepath.Clean(wantDir) {
				t.Errorf("upload dir = %q, want %q", gotDir, filepath.Clean(wantDir))
			}
		})
	}
}

// TestImportSessionManager_CompleteSessionRemovesStaleTrigram verifies stale trigram index files are removed on completion.
func TestImportSessionManager_CompleteSessionRemovesStaleTrigram(t *testing.T) {
	manager, _, destDir := newTestImportManager(t)
	data := createTestBinaryKHIBytes(t, "Cluster-Trigram")
	staleTrigram := filepath.Join(destDir, "inspection-imported-1.trigram")
	staleTrigramTmp := filepath.Join(destDir, "inspection-imported-1.trigram.tmp")
	if err := os.WriteFile(staleTrigram, []byte("stale"), 0644); err != nil {
		t.Fatalf("WriteFile stale trigram failed: %v", err)
	}
	if err := os.WriteFile(staleTrigramTmp, []byte("stale-tmp"), 0644); err != nil {
		t.Fatalf("WriteFile stale trigram tmp failed: %v", err)
	}
	session, err := manager.StartSession("test.khi", int64(len(data)))
	if err != nil {
		t.Fatalf("StartSession failed: %v", err)
	}
	if _, err := manager.WriteChunk(session.Token, 0, data); err != nil {
		t.Fatalf("WriteChunk failed: %v", err)
	}

	result, err := manager.CompleteSession(session.Token)

	if err != nil {
		t.Fatalf("CompleteSession failed: %v", err)
	}
	if result.InspectionID != "inspection-imported-1" {
		t.Fatalf("InspectionID = %q, want %q", result.InspectionID, "inspection-imported-1")
	}
	if _, err := os.Stat(filepath.Join(destDir, result.InspectionID+".khi")); err != nil {
		t.Errorf("persisted KHI file missing: %v", err)
	}
	if _, err := os.Stat(staleTrigram); !os.IsNotExist(err) {
		t.Errorf("stale trigram file was not removed (err=%v)", err)
	}
	if _, err := os.Stat(staleTrigramTmp); !os.IsNotExist(err) {
		t.Errorf("stale trigram tmp file was not removed (err=%v)", err)
	}
}

// TestImportSessionManager_CompleteSessionDeduplicatesNames verifies duplicate inspection names receive unique suffixed names.
func TestImportSessionManager_CompleteSessionDeduplicatesNames(t *testing.T) {
	manager, server, _ := newTestImportManager(t)
	data := createTestBinaryKHIBytes(t, "Shared-Cluster")
	firstSession, err := manager.StartSession("first.khi", int64(len(data)))
	if err != nil {
		t.Fatalf("StartSession first failed: %v", err)
	}
	if _, err := manager.WriteChunk(firstSession.Token, 0, data); err != nil {
		t.Fatalf("WriteChunk first failed: %v", err)
	}
	secondSession, err := manager.StartSession("second.khi", int64(len(data)))
	if err != nil {
		t.Fatalf("StartSession second failed: %v", err)
	}
	if _, err := manager.WriteChunk(secondSession.Token, 0, data); err != nil {
		t.Fatalf("WriteChunk second failed: %v", err)
	}

	firstResult, err := manager.CompleteSession(firstSession.Token)
	if err != nil {
		t.Fatalf("CompleteSession first failed: %v", err)
	}
	secondResult, err := manager.CompleteSession(secondSession.Token)
	if err != nil {
		t.Fatalf("CompleteSession second failed: %v", err)
	}

	if firstResult.InspectionID == secondResult.InspectionID {
		t.Errorf("expected distinct InspectionIDs, both got %q", firstResult.InspectionID)
	}
	if firstResult.InspectionName != "Shared-Cluster" {
		t.Errorf("first InspectionName = %q, want %q", firstResult.InspectionName, "Shared-Cluster")
	}
	if secondResult.InspectionName != "Shared-Cluster(1)" {
		t.Errorf("second InspectionName = %q, want %q", secondResult.InspectionName, "Shared-Cluster(1)")
	}
	secondHeader := requireHeaderMetadata(t, server, secondResult.InspectionID)
	if secondHeader.InspectionName != secondResult.InspectionName {
		t.Errorf("registered HeaderMetadata.InspectionName = %q, want %q", secondHeader.InspectionName, secondResult.InspectionName)
	}
}

func createTestBinaryKHIBytes(t *testing.T, inspectionName string) []byte {
	t.Helper()
	var buf bytes.Buffer
	writer, err := khifilev6.NewWriter(&buf)
	if err != nil {
		t.Fatalf("failed to create writer: %v", err)
	}

	metadataChunk := &pb.MetadataChunk{
		Metadata: []*pb.MetadataItem{
			{
				Payload: &pb.MetadataItem_Header{
					Header: &pb.HeaderMetadata{
						InspectionName: proto.String(inspectionName),
						InspectionType: proto.String("gcp-gke"),
					},
				},
			},
		},
	}
	if err := writer.WriteChunk(khifilev6.ChunkTypeMetadata, metadataChunk); err != nil {
		t.Fatalf("failed to write metadata chunk: %v", err)
	}
	return buf.Bytes()
}

func newTestImportManager(t *testing.T) (*ImportSessionManager, *coreinspection.InspectionTaskServer, string) {
	t.Helper()
	tempDir := t.TempDir()
	destDir := t.TempDir()
	ioConfig := &inspectioncore.IOConfig{
		TemporaryFolder: tempDir,
		DataDestination: destDir,
	}
	server, err := coreinspection.NewServer(ioConfig)
	if err != nil {
		t.Fatalf("NewServer failed: %v", err)
	}
	manager := NewImportSessionManager(server, ioConfig)
	t.Cleanup(manager.Close)
	return manager, server, destDir
}

func requireHeaderMetadata(t *testing.T, server *coreinspection.InspectionTaskServer, inspectionID string) *inspectionmetadata.HeaderMetadata {
	t.Helper()
	runner := server.GetInspection(inspectionID)
	if runner == nil {
		t.Fatalf("registered inspection runner not found in server: %s", inspectionID)
	}
	md, err := runner.Metadata()
	if err != nil {
		t.Fatalf("runner.Metadata() failed: %v", err)
	}
	header, ok := md[inspectionmetadata.HeaderMetadataKey.Key()].(*inspectionmetadata.HeaderMetadata)
	if !ok {
		t.Fatalf("HeaderMetadata missing or unexpected type: %T", md[inspectionmetadata.HeaderMetadataKey.Key()])
	}
	return header
}

func splitIntoChunks(data []byte, chunkSize int) []uploadChunk {
	chunks := make([]uploadChunk, 0, (len(data)+chunkSize-1)/chunkSize)
	for offset := 0; offset < len(data); offset += chunkSize {
		end := offset + chunkSize
		if end > len(data) {
			end = len(data)
		}
		chunks = append(chunks, uploadChunk{
			offset: int64(offset),
			data:   data[offset:end],
		})
	}
	return chunks
}

func uploadChunksReverse(manager *ImportSessionManager, token string, chunks []uploadChunk) error {
	for i := len(chunks) - 1; i >= 0; i-- {
		chunk := chunks[i]
		if _, err := manager.WriteChunk(token, chunk.offset, chunk.data); err != nil {
			return err
		}
	}
	return nil
}

func uploadChunksConcurrent(manager *ImportSessionManager, token string, chunks []uploadChunk) error {
	start := make(chan struct{})
	errs := make([]error, len(chunks))
	var readyWG sync.WaitGroup
	var doneWG sync.WaitGroup
	for i, chunk := range chunks {
		readyWG.Add(1)
		doneWG.Add(1)
		go func(idx int, c uploadChunk) {
			defer doneWG.Done()
			readyWG.Done()
			<-start
			_, errs[idx] = manager.WriteChunk(token, c.offset, c.data)
		}(i, chunk)
	}
	readyWG.Wait()
	close(start)
	doneWG.Wait()
	return errors.Join(errs...)
}

func mustStartSession(t *testing.T, manager *ImportSessionManager, fileName string, totalSize int64) *ImportSession {
	t.Helper()
	session, err := manager.StartSession(fileName, totalSize)
	if err != nil {
		t.Fatalf("StartSession failed: %v", err)
	}
	return session
}

func mustWriteChunk(t *testing.T, manager *ImportSessionManager, token string, offset int64, data []byte) {
	t.Helper()
	if _, err := manager.WriteChunk(token, offset, data); err != nil {
		t.Fatalf("WriteChunk failed: %v", err)
	}
}
