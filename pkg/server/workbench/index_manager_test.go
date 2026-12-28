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

package workbench

import (
	"bytes"
	"compress/gzip"
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/protobuf/proto"

	"github.com/GoogleCloudPlatform/khi/pkg/common/structured"
	khifilepb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/id"
	khifilev6model "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
	"github.com/GoogleCloudPlatform/khi/pkg/model/log"
)

func createTestKhiFile(t *testing.T, dir string, inspectionID string) {
	t.Helper()
	idGen := id.NewGenerator()

	filePath := filepath.Join(dir, inspectionID+".khi")
	f, err := os.Create(filePath)
	if err != nil {
		t.Fatalf("failed to create test file: %v", err)
	}
	defer f.Close()

	writer, err := khifilev6model.NewWriter(f)
	if err != nil {
		t.Fatalf("failed to create writer: %v", err)
	}

	b := khifilev6model.NewBuilder(idGen, writer)
	node := structured.NewStandardMap(
		[]string{"name", "message"},
		[]structured.Node{
			structured.NewStandardScalarNode("nginx-pod"),
			structured.NewStandardScalarNode("hello nginx"),
		},
	)
	severityID := uint32(1)
	logTypeID := uint32(2)
	if err := b.LogAccumulator.AddLog(&khifilev6model.StagingLog{
		Log:       log.NewLog(idGen, structured.NewNodeReader(node)),
		Summary:   "nginx log",
		Timestamp: time.Date(2026, 4, 29, 8, 0, 0, 0, time.UTC),
		Severity:  &khifilev6.Severity{Id: &severityID},
		LogType:   &khifilev6.LogType{Id: &logTypeID},
	}); err != nil {
		t.Fatalf("failed to add log: %v", err)
	}

	if err := b.Build(t.Context()); err != nil {
		t.Fatalf("failed to build KHI file: %v", err)
	}
}

func TestInspectionIndexManager(t *testing.T) {
	tempDir := t.TempDir()
	const inspectionID = "test-insp-001"
	createTestKhiFile(t, tempDir, inspectionID)

	mgr := NewInspectionIndexManager(nil, tempDir)

	testCases := []struct {
		name       string
		testAction func(t *testing.T)
	}{
		{
			name: "async indexing builds index and saves to disk",
			testAction: func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()

				ch, unsubscribe := mgr.SubscribeIndexProgress(ctx, inspectionID)
				defer unsubscribe()

				mgr.StartAsyncIndexing(ctx, inspectionID)

				var lastEvent IndexProgressEvent
				for ev := range ch {
					lastEvent = ev
					if ev.State == IndexStateReady || ev.State == IndexStateFailed {
						break
					}
				}

				if lastEvent.State != IndexStateReady {
					t.Fatalf("expected IndexStateReady, got %v with error: %v", lastEvent.State, lastEvent.Err)
				}

				// Verify disk file was created
				diskPath := filepath.Join(tempDir, inspectionID+".trigram")
				if _, err := os.Stat(diskPath); err != nil {
					t.Fatalf("expected trigram disk file to exist at %s: %v", diskPath, err)
				}

				// Verify query candidate search
				idx, ok := mgr.GetTrigramIndex(inspectionID)
				if !ok || idx == nil {
					t.Fatalf("expected GetTrigramIndex to return ready index")
				}

				bm := idx.FindCandidateLogs("nginx")
				if bm == nil || bm.IsEmpty() {
					t.Errorf("expected candidate logs for 'nginx' to be non-empty, got %v", bm)
				}
				bmCoredns := idx.FindCandidateLogs("coredns")
				if bmCoredns != nil && !bmCoredns.IsEmpty() {
					t.Errorf("expected candidate logs for 'coredns' to be empty, got %v", bmCoredns)
				}
			},
		},
		{
			name: "second manager loads existing index directly from disk cache",
			testAction: func(t *testing.T) {
				newMgr := NewInspectionIndexManager(nil, tempDir)

				// Should fast-load from disk without starting async indexing
				idx, ok := newMgr.GetTrigramIndex(inspectionID)
				if !ok || idx == nil {
					t.Fatalf("expected GetTrigramIndex to load index from disk")
				}

				bm := idx.FindCandidateLogs("nginx")
				if bm == nil || bm.IsEmpty() {
					t.Errorf("expected candidate logs for 'nginx' to be non-empty, got %v", bm)
				}
			},
		},
		{
			name: "nonexistent inspection reports error",
			testAction: func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()

				const nonExistentID = "nonexistent-insp"
				ch, unsubscribe := mgr.SubscribeIndexProgress(ctx, nonExistentID)
				defer unsubscribe()

				mgr.StartAsyncIndexing(ctx, nonExistentID)

				var lastEvent IndexProgressEvent
				for ev := range ch {
					lastEvent = ev
					if ev.State == IndexStateFailed {
						break
					}
				}

				if lastEvent.State != IndexStateFailed {
					t.Errorf("expected IndexStateFailed for nonexistent inspection, got %v", lastEvent.State)
				}
			},
		},
		{
			name: "delete index removes memory cache and disk file",
			testAction: func(t *testing.T) {
				mgr.DeleteIndex(inspectionID)

				diskPath := filepath.Join(tempDir, inspectionID+".trigram")
				if _, err := os.Stat(diskPath); !os.IsNotExist(err) {
					t.Errorf("expected trigram disk file to be removed, stat err: %v", err)
				}

				if _, ok := mgr.GetTrigramIndex(inspectionID); ok {
					t.Errorf("expected index to be evicted from memory and disk")
				}
			},
		},
		{
			name: "concurrent async indexing requests deduplicate via singleflight",
			testAction: func(t *testing.T) {
				const concurrentInspID = "test-concurrent-insp"
				createTestKhiFile(t, tempDir, concurrentInspID)

				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()

				var wg sync.WaitGroup
				subscribersCount := 5
				events := make([]IndexProgressEvent, subscribersCount)

				for i := 0; i < subscribersCount; i++ {
					wg.Add(1)
					go func(idx int) {
						defer wg.Done()
						ch, unsub := mgr.SubscribeIndexProgress(ctx, concurrentInspID)
						defer unsub()

						mgr.StartAsyncIndexing(ctx, concurrentInspID)

						for ev := range ch {
							events[idx] = ev
							if ev.State == IndexStateReady || ev.State == IndexStateFailed {
								break
							}
						}
					}(i)
				}

				wg.Wait()

				for i, ev := range events {
					if ev.State != IndexStateReady {
						t.Errorf("subscriber %d expected IndexStateReady, got %v", i, ev.State)
					}
				}
			},
		},
		{
			name: "stale trigram index is discarded if .khi file is modified",
			testAction: func(t *testing.T) {
				const staleInspID = "test-stale-insp"
				createTestKhiFile(t, tempDir, staleInspID)

				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()

				ch, unsubscribe := mgr.SubscribeIndexProgress(ctx, staleInspID)
				defer unsubscribe()

				mgr.StartAsyncIndexing(ctx, staleInspID)
				for ev := range ch {
					if ev.State == IndexStateReady || ev.State == IndexStateFailed {
						break
					}
				}

				diskPath := filepath.Join(tempDir, staleInspID+".trigram")
				if _, err := os.Stat(diskPath); err != nil {
					t.Fatalf("expected trigram disk file to exist: %v", err)
				}

				// Touch the .khi file so its ModTime is in the future compared to .trigram
				khiPath := filepath.Join(tempDir, staleInspID+".khi")
				newTime := time.Now().Add(10 * time.Second)
				if err := os.Chtimes(khiPath, newTime, newTime); err != nil {
					t.Fatalf("failed to update khi file mtime: %v", err)
				}

				// Evict from memory cache
				mgr.mu.Lock()
				delete(mgr.memoryCache, staleInspID)
				mgr.mu.Unlock()

				// Next GetTrigramIndex should detect stale file, delete it, and return false
				idx, ok := mgr.GetTrigramIndex(staleInspID)
				if ok || idx != nil {
					t.Errorf("expected GetTrigramIndex to reject stale index, but got ok=true")
				}
				if _, err := os.Stat(diskPath); !os.IsNotExist(err) {
					t.Errorf("expected stale trigram file to be removed from disk, stat err: %v", err)
				}
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, tc.testAction)
	}
}

func TestInspectionIndexManager_SubscribeInitialState(t *testing.T) {
	tempDir := t.TempDir()
	mgr := NewInspectionIndexManager(nil, tempDir)

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	ch, unsubscribe := mgr.SubscribeIndexProgress(ctx, "unstarted-id")
	defer unsubscribe()

	select {
	case ev := <-ch:
		if diff := cmp.Diff(IndexStateNotStarted, ev.State); diff != "" {
			t.Errorf("initial state mismatch (-want +got):\n%s", diff)
		}
	case <-ctx.Done():
		t.Fatalf("timed out waiting for initial event")
	}
}

// TestInspectionIndexManager_GetCachedTrigramIndex verifies that GetCachedTrigramIndex only returns memory-resident indexes without reading from disk.
func TestInspectionIndexManager_GetCachedTrigramIndex(t *testing.T) {
	tempDir := t.TempDir()
	const inspectionID = "cached-trigram-test"
	createTestKhiFile(t, tempDir, inspectionID)

	builderMgr := NewInspectionIndexManager(nil, tempDir)
	builderMgr.StartAsyncIndexing(context.Background(), inspectionID)
	builderMgr.Wait()

	coldMgr := NewInspectionIndexManager(nil, tempDir)

	if idx, ok := coldMgr.GetCachedTrigramIndex(inspectionID); ok {
		t.Fatalf("GetCachedTrigramIndex() before disk load = (%v, true), want (nil, false)", idx)
	}

	loadedIdx, ok := coldMgr.GetTrigramIndex(inspectionID)
	if !ok {
		t.Fatalf("GetTrigramIndex() ok = false, want true")
	}

	gotIdx, gotOK := coldMgr.GetCachedTrigramIndex(inspectionID)
	if !gotOK {
		t.Fatalf("GetCachedTrigramIndex() after memory population ok = false, want true")
	}
	if gotIdx != loadedIdx {
		t.Errorf("GetCachedTrigramIndex() = %p, want %p", gotIdx, loadedIdx)
	}
}

// TestInspectionIndexManager_BuildTrigramIndexFromReader verifies non-target chunk skipping before decompression and malformed target chunk handling.
func TestInspectionIndexManager_BuildTrigramIndexFromReader(t *testing.T) {
	type wantSearchHits struct {
		SummaryHit bool
		BodyHit    bool
		AbsentHit  bool
	}

	testCases := []struct {
		name    string
		build   func(t *testing.T) *bytes.Buffer
		want    wantSearchHits
		wantErr bool
	}{
		// Skips invalid non-gzip metadata, style, timeline, and metric chunks 7-9 while indexing client intern pool, server intern pool, and log chunks.
		{
			name: "skips metric chunks 7-9 and other non-target chunks with invalid gzip bytes",
			build: func(t *testing.T) *bytes.Buffer {
				var buf bytes.Buffer
				writer, err := khifilev6model.NewWriter(&buf)
				if err != nil {
					t.Fatalf("NewWriter() unexpected error: %v", err)
				}
				invalidChunks := []*khifilev6model.RawChunk{
					{Type: khifilev6model.ChunkTypeMetadata, Data: []byte("not-gzip-metadata")},
					{Type: khifilev6model.ChunkTypeMetricCatalog, Data: []byte("not-gzip-metric-catalog")},
				}
				for _, raw := range invalidChunks {
					if err := writer.WriteRawChunk(raw); err != nil {
						t.Fatalf("WriteRawChunk(%d) unexpected error: %v", raw.Type, err)
					}
				}

				const (
					summaryStrID   uint32 = 1
					fieldKeyStrID  uint32 = id.ServerStringIDBase + 1
					bodyValueStrID uint32 = id.ServerStringIDBase + 2
					fieldPathSetID uint32 = 1
					bodyStructID   uint32 = 1
				)
				if err := writer.WriteChunk(khifilev6model.ChunkTypeInternPool, &khifilev6.InterningPoolChunk{
					Strings: []*khifilev6.InternString{
						{Id: proto.Uint32(summaryStrID), Value: proto.String("summary-alpha-token")},
					},
				}); err != nil {
					t.Fatalf("WriteChunk(InternPool) unexpected error: %v", err)
				}
				if err := writer.WriteChunk(khifilev6model.ChunkTypeServerInternPool, &khifilev6.InterningPoolChunk{
					Strings: []*khifilev6.InternString{
						{Id: proto.Uint32(fieldKeyStrID), Value: proto.String("message")},
						{Id: proto.Uint32(bodyValueStrID), Value: proto.String("body-beta-token")},
					},
					FieldPathSets: []*khifilev6.InternFieldPathSet{
						{Id: proto.Uint32(fieldPathSetID), FieldPathStringIds: []uint32{fieldKeyStrID}},
					},
					Structs: []*khifilepb.InternedStruct{
						{
							Id:             proto.Uint32(bodyStructID),
							FieldPathSetId: proto.Uint32(fieldPathSetID),
							Values: []*khifilepb.InternedValue{
								{Kind: &khifilepb.InternedValue_StringValue{StringValue: bodyValueStrID}},
							},
						},
					},
				}); err != nil {
					t.Fatalf("WriteChunk(ServerInternPool) unexpected error: %v", err)
				}
				if err := writer.WriteChunk(khifilev6model.ChunkTypeLog, &khifilev6.LogChunk{
					Logs: []*khifilev6.Log{
						{
							Id:              proto.Uint32(1),
							SummaryStringId: proto.Uint32(summaryStrID),
							BodyStructId:    proto.Uint32(bodyStructID),
						},
					},
				}); err != nil {
					t.Fatalf("WriteChunk(Log) unexpected error: %v", err)
				}

				trailingInvalidChunks := []*khifilev6model.RawChunk{
					{Type: khifilev6model.ChunkTypeTimelineStyle, Data: []byte("not-gzip-style")},
					{Type: khifilev6model.ChunkTypeTimeline, Data: []byte("not-gzip-timeline")},
					{Type: khifilev6model.ChunkTypeMetricSeries, Data: []byte("not-gzip-metric-series")},
					{Type: khifilev6model.ChunkTypeMetricData, Data: []byte("not-gzip-metric-data")},
				}
				for _, raw := range trailingInvalidChunks {
					if err := writer.WriteRawChunk(raw); err != nil {
						t.Fatalf("WriteRawChunk(%d) unexpected error: %v", raw.Type, err)
					}
				}
				return &buf
			},
			want: wantSearchHits{
				SummaryHit: true,
				BodyHit:    true,
				AbsentHit:  false,
			},
			wantErr: false,
		},
		// Ignores log entries missing an ID while indexing sibling entries with IDs.
		{
			name: "ignores log entries without an ID",
			build: func(t *testing.T) *bytes.Buffer {
				var buf bytes.Buffer
				writer, err := khifilev6model.NewWriter(&buf)
				if err != nil {
					t.Fatalf("NewWriter() unexpected error: %v", err)
				}
				if err := writer.WriteChunk(khifilev6model.ChunkTypeInternPool, &khifilev6.InterningPoolChunk{
					Strings: []*khifilev6.InternString{
						{Id: proto.Uint32(1), Value: proto.String("summary-alpha-token")},
						{Id: proto.Uint32(2), Value: proto.String("absent-gamma-token")},
					},
				}); err != nil {
					t.Fatalf("WriteChunk(InternPool) unexpected error: %v", err)
				}
				if err := writer.WriteChunk(khifilev6model.ChunkTypeLog, &khifilev6.LogChunk{
					Logs: []*khifilev6.Log{
						{SummaryStringId: proto.Uint32(2)},
						{Id: proto.Uint32(7), SummaryStringId: proto.Uint32(1)},
					},
				}); err != nil {
					t.Fatalf("WriteChunk(Log) unexpected error: %v", err)
				}
				return &buf
			},
			want: wantSearchHits{
				SummaryHit: true,
				BodyHit:    false,
				AbsentHit:  false,
			},
			wantErr: false,
		},
		// Returns an error when a target ChunkTypeLog contains invalid non-gzip bytes.
		{
			name: "fails when target log chunk has invalid gzip bytes",
			build: func(t *testing.T) *bytes.Buffer {
				var buf bytes.Buffer
				writer, err := khifilev6model.NewWriter(&buf)
				if err != nil {
					t.Fatalf("NewWriter() unexpected error: %v", err)
				}
				if err := writer.WriteRawChunk(&khifilev6model.RawChunk{
					Type: khifilev6model.ChunkTypeLog,
					Data: []byte("not-gzip-log"),
				}); err != nil {
					t.Fatalf("WriteRawChunk() unexpected error: %v", err)
				}
				return &buf
			},
			wantErr: true,
		},
		// Returns an error when a target ChunkTypeLog contains invalid protobuf bytes.
		{
			name: "fails when target log chunk has corrupt protobuf bytes",
			build: func(t *testing.T) *bytes.Buffer {
				return buildArchiveWithCorruptProtobufChunk(t, khifilev6model.ChunkTypeLog)
			},
			wantErr: true,
		},
		// Returns an error when a target ChunkTypeInternPool contains invalid protobuf bytes.
		{
			name: "fails when target intern pool chunk has corrupt protobuf bytes",
			build: func(t *testing.T) *bytes.Buffer {
				return buildArchiveWithCorruptProtobufChunk(t, khifilev6model.ChunkTypeInternPool)
			},
			wantErr: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			mgr := NewInspectionIndexManager(nil, t.TempDir())
			buf := tc.build(t)

			idx, err := mgr.buildTrigramIndexFromReader(buf, nil)

			if (err != nil) != tc.wantErr {
				t.Fatalf("buildTrigramIndexFromReader() error = %v, wantErr = %v", err, tc.wantErr)
			}
			if tc.wantErr {
				return
			}
			summaryBM := idx.FindCandidateLogs("summary-alpha-token")
			bodyBM := idx.FindCandidateLogs("body-beta-token")
			absentBM := idx.FindCandidateLogs("absent-gamma-token")
			got := wantSearchHits{
				SummaryHit: summaryBM != nil && !summaryBM.IsEmpty(),
				BodyHit:    bodyBM != nil && !bodyBM.IsEmpty(),
				AbsentHit:  absentBM != nil && !absentBM.IsEmpty(),
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("candidate log hits mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// buildArchiveWithCorruptProtobufChunk builds a KHI v6 archive containing one gzip-compressed chunk with invalid protobuf bytes.
func buildArchiveWithCorruptProtobufChunk(t *testing.T, chunkType khifilev6model.ChunkType) *bytes.Buffer {
	t.Helper()
	var gzBuf bytes.Buffer
	gw := gzip.NewWriter(&gzBuf)
	if _, err := gw.Write([]byte{0xff, 0xff, 0xff}); err != nil {
		t.Fatalf("gzip.Writer.Write() unexpected error: %v", err)
	}
	if err := gw.Close(); err != nil {
		t.Fatalf("gzip.Writer.Close() unexpected error: %v", err)
	}

	var buf bytes.Buffer
	writer, err := khifilev6model.NewWriter(&buf)
	if err != nil {
		t.Fatalf("NewWriter() unexpected error: %v", err)
	}
	if err := writer.WriteRawChunk(&khifilev6model.RawChunk{
		Type: chunkType,
		Data: gzBuf.Bytes(),
	}); err != nil {
		t.Fatalf("WriteRawChunk() unexpected error: %v", err)
	}
	return &buf
}
