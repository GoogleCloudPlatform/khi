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
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/protobuf/proto"

	"github.com/GoogleCloudPlatform/khi/pkg/common/typedmap"
	inspectionmetadata "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/metadata"
	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
	khifilev6 "github.com/GoogleCloudPlatform/khi/pkg/model/khifile/v6"
)

type wantExtractedMetadata struct {
	Header           *inspectionmetadata.HeaderMetadata
	Queries          []*inspectionmetadata.QueryItem
	FilterVocabulary *inspectionmetadata.FilterVocabulary
	ProgressPhase    inspectionmetadata.TaskProgressPhase
	HasErrorMetadata bool
}

// TestValidateAndExtractMetadata verifies KHI v6 archive validation, metadata extraction, and pointer invariants.
func TestValidateAndExtractMetadata(t *testing.T) {
	testCases := []struct {
		name      string
		setupFile func(t *testing.T, dir string) string
		want      wantExtractedMetadata
		wantErr   bool
	}{
		// Extracts all header fields, queries, filter vocabulary, and default progress/error metadata from a full KHI file.
		{
			name: "valid KHI file with full metadata",
			setupFile: func(t *testing.T, dir string) string {
				items := []*pb.MetadataItem{
					{
						Payload: &pb.MetadataItem_Header{
							Header: &pb.HeaderMetadata{
								InspectionName:         proto.String("Cluster-Alpha"),
								InspectionType:         proto.String("gcp-gke"),
								InspectionTypeIconPath: proto.String("assets/icons/gke.svg"),
								StartTimeUnixSeconds:   proto.Int64(1700000000),
								EndTimeUnixSeconds:     proto.Int64(1700003600),
								InspectTimeUnixSeconds: proto.Int64(1700004000),
								SuggestedFilename:      proto.String("cluster-alpha.khi"),
								FileSize:               proto.Int64(4096),
							},
						},
					},
					{
						Payload: &pb.MetadataItem_Query{
							Query: &pb.QueryMetadata{
								Queries: []*pb.QueryItem{
									{
										Id:    proto.String("q1"),
										Name:  proto.String("Audit Logs"),
										Query: proto.String("resource.type=\"k8s_cluster\""),
									},
								},
							},
						},
					},
					{
						Payload: &pb.MetadataItem_FilterVocabulary{
							FilterVocabulary: &pb.FilterVocabularyMetadata{
								TimelineTypes: []*pb.TimelineTypeVocabulary{
									{
										Label:        proto.String("kind"),
										NameCount:    proto.Uint32(2),
										ExampleNames: []string{"node", "pod"},
									},
								},
								LogTypes: []string{"k8s_audit"},
							},
						},
					},
				}
				return createTestKHIFile(t, dir, items)
			},
			want: wantExtractedMetadata{
				Header: &inspectionmetadata.HeaderMetadata{
					InspectionType:         "gcp-gke",
					InspectionName:         "Cluster-Alpha",
					InspectionTypeIconPath: "assets/icons/gke.svg",
					StartTimeUnixSeconds:   1700000000,
					EndTimeUnixSeconds:     1700003600,
					InspectTimeUnixSeconds: 1700004000,
					SuggestedFileName:      "cluster-alpha.khi",
					FileSize:               4096,
				},
				Queries: []*inspectionmetadata.QueryItem{
					{
						Id:    "q1",
						Name:  "Audit Logs",
						Query: `resource.type="k8s_cluster"`,
					},
				},
				FilterVocabulary: &inspectionmetadata.FilterVocabulary{
					TimelineTypes: []inspectionmetadata.TimelineTypeVocabulary{
						{Label: "kind", NameCount: 2, ExampleNames: []string{"node", "pod"}},
					},
					LogTypes: []string{"k8s_audit"},
				},
				ProgressPhase:    inspectionmetadata.TaskPhaseDone,
				HasErrorMetadata: true,
			},
			wantErr: false,
		},
		// Leaves optional query and filter vocabulary keys unset when omitted from a valid KHI file.
		{
			name: "valid KHI file without filter vocabulary leaves key unset",
			setupFile: func(t *testing.T, dir string) string {
				items := []*pb.MetadataItem{
					{
						Payload: &pb.MetadataItem_Header{
							Header: &pb.HeaderMetadata{
								InspectionName: proto.String("Legacy-Cluster"),
								InspectionType: proto.String("gcp-gke"),
							},
						},
					},
				}
				return createTestKHIFile(t, dir, items)
			},
			want: wantExtractedMetadata{
				Header: &inspectionmetadata.HeaderMetadata{
					InspectionName: "Legacy-Cluster",
					InspectionType: "gcp-gke",
				},
				ProgressPhase:    inspectionmetadata.TaskPhaseDone,
				HasErrorMetadata: true,
			},
			wantErr: false,
		},
		// Rejects a valid KHI container that does not include any header metadata item.
		{
			name: "KHI file without header metadata",
			setupFile: func(t *testing.T, dir string) string {
				return createTestKHIFile(t, dir, nil)
			},
			wantErr: true,
		},
		// Rejects a file that lacks the KHI v6 container magic header.
		{
			name: "corrupted non-KHI file",
			setupFile: func(t *testing.T, dir string) string {
				return writeTestFileBytes(t, dir, "corrupted.khi", []byte("NOT_A_KHI_FILE_DATA"))
			},
			wantErr: true,
		},
		// Returns an error when the target KHI file path does not exist.
		{
			name: "non-existent file",
			setupFile: func(t *testing.T, dir string) string {
				return filepath.Join(dir, "non_existent.khi")
			},
			wantErr: true,
		},
		// Merges queries split across multiple MetadataItem_Query items and MetadataChunks without overwriting earlier queries.
		{
			name: "merges queries across multiple metadata items and metadata chunks",
			setupFile: func(t *testing.T, dir string) string {
				var buf bytes.Buffer
				writer := mustNewKHIWriter(t, &buf)
				chunk1 := &pb.MetadataChunk{
					Metadata: []*pb.MetadataItem{
						{
							Payload: &pb.MetadataItem_Header{
								Header: &pb.HeaderMetadata{
									InspectionName: proto.String("Split-Queries"),
									InspectionType: proto.String("gcp-gke"),
								},
							},
						},
						{
							Payload: &pb.MetadataItem_Query{
								Query: &pb.QueryMetadata{
									Queries: []*pb.QueryItem{
										{Id: proto.String("q1"), Name: proto.String("Query 1"), Query: proto.String("q1-expr")},
									},
								},
							},
						},
					},
				}
				chunk2 := &pb.MetadataChunk{
					Metadata: []*pb.MetadataItem{
						{
							Payload: &pb.MetadataItem_Query{
								Query: &pb.QueryMetadata{
									Queries: []*pb.QueryItem{
										{Id: proto.String("q2"), Name: proto.String("Query 2"), Query: proto.String("q2-expr")},
									},
								},
							},
						},
						{
							Payload: &pb.MetadataItem_Query{
								Query: &pb.QueryMetadata{
									Queries: []*pb.QueryItem{
										{Id: proto.String("q3"), Name: proto.String("Query 3"), Query: proto.String("q3-expr")},
									},
								},
							},
						},
					},
				}
				mustWriteKHIChunk(t, writer, khifilev6.ChunkTypeMetadata, chunk1)
				mustWriteKHIChunk(t, writer, khifilev6.ChunkTypeMetadata, chunk2)
				return writeTestFileBytes(t, dir, "split_queries.khi", buf.Bytes())
			},
			want: wantExtractedMetadata{
				Header: &inspectionmetadata.HeaderMetadata{
					InspectionName: "Split-Queries",
					InspectionType: "gcp-gke",
				},
				Queries: []*inspectionmetadata.QueryItem{
					{Id: "q1", Name: "Query 1", Query: "q1-expr"},
					{Id: "q2", Name: "Query 2", Query: "q2-expr"},
					{Id: "q3", Name: "Query 3", Query: "q3-expr"},
				},
				ProgressPhase:    inspectionmetadata.TaskPhaseDone,
				HasErrorMetadata: true,
			},
			wantErr: false,
		},
		// Rejects a KHI file whose metadata chunk contains invalid protobuf bytes.
		{
			name: "corrupt protobuf payload in metadata chunk",
			setupFile: func(t *testing.T, dir string) string {
				var buf bytes.Buffer
				writer := mustNewKHIWriter(t, &buf)
				mustWriteRawKHIChunk(t, writer, compressInvalidProtobufChunk(t))
				return writeTestFileBytes(t, dir, "bad_proto.khi", buf.Bytes())
			},
			wantErr: true,
		},
		// Rejects a KHI file when a trailing chunk after a valid header is truncated or corrupt.
		{
			name: "truncated chunk payload after valid header",
			setupFile: func(t *testing.T, dir string) string {
				var buf bytes.Buffer
				writer := mustNewKHIWriter(t, &buf)
				headerChunk := &pb.MetadataChunk{
					Metadata: []*pb.MetadataItem{
						{
							Payload: &pb.MetadataItem_Header{
								Header: &pb.HeaderMetadata{
									InspectionName: proto.String("Truncated-Tail"),
									InspectionType: proto.String("gcp-gke"),
								},
							},
						},
					},
				}
				mustWriteKHIChunk(t, writer, khifilev6.ChunkTypeMetadata, headerChunk)
				mustWriteKHIChunk(t, writer, khifilev6.ChunkTypeLog, &pb.Log{Id: proto.Uint32(1)})
				// Append an incomplete chunk header/gzip stream so full-archive validation detects truncation.
				buf.Write([]byte{0x20, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x1f, 0x8b})
				return writeTestFileBytes(t, dir, "truncated.khi", buf.Bytes())
			},
			wantErr: true,
		},
		// Skips metric chunks 7-9 without decompressing their payloads while still extracting metadata chunks.
		{
			name: "skips metric chunks 7-9 with non-gzip payloads without decompressing",
			setupFile: func(t *testing.T, dir string) string {
				var buf bytes.Buffer
				writer := mustNewKHIWriter(t, &buf)
				mustWriteRawKHIChunk(t, writer, &khifilev6.RawChunk{
					Type: khifilev6.ChunkTypeMetricCatalog,
					Data: []byte("not-valid-gzip-metric-catalog"),
				})
				headerChunk := &pb.MetadataChunk{
					Metadata: []*pb.MetadataItem{
						{
							Payload: &pb.MetadataItem_Header{
								Header: &pb.HeaderMetadata{
									InspectionName: proto.String("With-Metric-Chunks"),
									InspectionType: proto.String("gcp-gke"),
								},
							},
						},
					},
				}
				mustWriteKHIChunk(t, writer, khifilev6.ChunkTypeMetadata, headerChunk)
				mustWriteRawKHIChunk(t, writer, &khifilev6.RawChunk{
					Type: khifilev6.ChunkTypeMetricSeries,
					Data: []byte("not-valid-gzip-metric-series"),
				})
				mustWriteRawKHIChunk(t, writer, &khifilev6.RawChunk{
					Type: khifilev6.ChunkTypeMetricData,
					Data: []byte("not-valid-gzip-metric-data"),
				})
				return writeTestFileBytes(t, dir, "metric_chunks_skipped.khi", buf.Bytes())
			},
			want: wantExtractedMetadata{
				Header: &inspectionmetadata.HeaderMetadata{
					InspectionName: "With-Metric-Chunks",
					InspectionType: "gcp-gke",
				},
				ProgressPhase:    inspectionmetadata.TaskPhaseDone,
				HasErrorMetadata: true,
			},
			wantErr: false,
		},
		// Rejects a KHI file whose metadata chunk contains invalid non-gzip bytes.
		{
			name: "corrupt gzip payload in metadata chunk",
			setupFile: func(t *testing.T, dir string) string {
				var buf bytes.Buffer
				writer := mustNewKHIWriter(t, &buf)
				mustWriteRawKHIChunk(t, writer, &khifilev6.RawChunk{
					Type: khifilev6.ChunkTypeMetadata,
					Data: []byte("not-valid-gzip-metadata"),
				})
				return writeTestFileBytes(t, dir, "bad_gzip_metadata.khi", buf.Bytes())
			},
			wantErr: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			targetPath := tc.setupFile(t, tmpDir)

			header, metadataMap, err := ValidateAndExtractMetadata(targetPath)

			if (err != nil) != tc.wantErr {
				t.Fatalf("ValidateAndExtractMetadata() error = %v, wantErr = %v", err, tc.wantErr)
			}
			if tc.wantErr {
				return
			}
			headerFromMap, hasHeader := typedmap.Get(metadataMap, inspectionmetadata.HeaderMetadataKey)
			if !hasHeader || headerFromMap != header {
				t.Errorf("HeaderMetadataKey pointer mismatch: got (%v, found=%v), want %p", headerFromMap, hasHeader, header)
			}
			var queries []*inspectionmetadata.QueryItem
			if queryMetadata, found := typedmap.Get(metadataMap, inspectionmetadata.QueryMetadataKey); found {
				queries = queryMetadata.Queries
			}
			var filterVocab *inspectionmetadata.FilterVocabulary
			if vocabMetadata, found := typedmap.Get(metadataMap, inspectionmetadata.FilterVocabularyMetadataKey); found {
				vocab := vocabMetadata.Get()
				filterVocab = &vocab
			}
			var progressPhase inspectionmetadata.TaskProgressPhase
			if progressMetadata, found := typedmap.Get(metadataMap, inspectionmetadata.ProgressMetadataKey); found {
				progressPhase = progressMetadata.Snapshot().Phase
			}
			_, hasErrorMetadata := typedmap.Get(metadataMap, inspectionmetadata.ErrorMessageSetMetadataKey)
			got := wantExtractedMetadata{
				Header:           header,
				Queries:          queries,
				FilterVocabulary: filterVocab,
				ProgressPhase:    progressPhase,
				HasErrorMetadata: hasErrorMetadata,
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("ValidateAndExtractMetadata() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestMetadataChunks verifies streaming metadata chunk iteration, non-metadata skipping, early consumer break, and error reporting.
func TestMetadataChunks(t *testing.T) {
	testCases := []struct {
		name       string
		setup      func(t *testing.T) *khifilev6.Reader
		stopAfter  int
		wantChunks int
		wantErr    bool
	}{
		// Yields a single metadata chunk from a valid KHI stream.
		{
			name: "single metadata chunk",
			setup: func(t *testing.T) *khifilev6.Reader {
				var buf bytes.Buffer
				writer := mustNewKHIWriter(t, &buf)
				metadata := &pb.MetadataChunk{
					Metadata: []*pb.MetadataItem{
						{
							Payload: &pb.MetadataItem_Header{
								Header: &pb.HeaderMetadata{
									InspectionName: proto.String("test"),
								},
							},
						},
					},
				}
				mustWriteKHIChunk(t, writer, khifilev6.ChunkTypeMetadata, metadata)
				return mustNewKHIReader(t, &buf)
			},
			wantChunks: 1,
			wantErr:    false,
		},
		// Skips preceding non-metadata log chunks and yields the metadata chunk.
		{
			name: "metadata chunk and non-metadata chunk interleaved",
			setup: func(t *testing.T) *khifilev6.Reader {
				var buf bytes.Buffer
				writer := mustNewKHIWriter(t, &buf)
				mustWriteKHIChunk(t, writer, khifilev6.ChunkTypeLog, &pb.Log{Id: proto.Uint32(1)})
				metadata := &pb.MetadataChunk{
					Metadata: []*pb.MetadataItem{
						{
							Payload: &pb.MetadataItem_Header{
								Header: &pb.HeaderMetadata{
									InspectionName: proto.String("test-2"),
								},
							},
						},
					},
				}
				mustWriteKHIChunk(t, writer, khifilev6.ChunkTypeMetadata, metadata)
				return mustNewKHIReader(t, &buf)
			},
			wantChunks: 1,
			wantErr:    false,
		},
		// Yields zero chunks and no error when reading a header-only KHI stream with no chunks.
		{
			name: "empty file",
			setup: func(t *testing.T) *khifilev6.Reader {
				var buf bytes.Buffer
				mustNewKHIWriter(t, &buf)
				return mustNewKHIReader(t, &buf)
			},
			wantChunks: 0,
			wantErr:    false,
		},
		// Stops yielding additional metadata chunks immediately when the caller breaks early.
		{
			name: "stops iteration early when consumer breaks",
			setup: func(t *testing.T) *khifilev6.Reader {
				var buf bytes.Buffer
				writer := mustNewKHIWriter(t, &buf)
				mustWriteKHIChunk(t, writer, khifilev6.ChunkTypeMetadata, &pb.MetadataChunk{
					Metadata: []*pb.MetadataItem{
						{
							Payload: &pb.MetadataItem_Header{
								Header: &pb.HeaderMetadata{InspectionName: proto.String("first")},
							},
						},
					},
				})
				mustWriteKHIChunk(t, writer, khifilev6.ChunkTypeMetadata, &pb.MetadataChunk{
					Metadata: []*pb.MetadataItem{
						{
							Payload: &pb.MetadataItem_Header{
								Header: &pb.HeaderMetadata{InspectionName: proto.String("second")},
							},
						},
					},
				})
				return mustNewKHIReader(t, &buf)
			},
			stopAfter:  1,
			wantChunks: 1,
			wantErr:    false,
		},
		// Yields an unmarshal error when a metadata chunk contains invalid protobuf bytes.
		{
			name: "returns error on corrupt protobuf in metadata chunk",
			setup: func(t *testing.T) *khifilev6.Reader {
				var buf bytes.Buffer
				writer := mustNewKHIWriter(t, &buf)
				mustWriteRawKHIChunk(t, writer, compressInvalidProtobufChunk(t))
				return mustNewKHIReader(t, &buf)
			},
			wantChunks: 0,
			wantErr:    true,
		},
		// Yields the first metadata chunk and then returns a read error on a truncated trailing chunk.
		{
			name: "returns error on truncated chunk after valid header",
			setup: func(t *testing.T) *khifilev6.Reader {
				var buf bytes.Buffer
				writer := mustNewKHIWriter(t, &buf)
				metadata := &pb.MetadataChunk{
					Metadata: []*pb.MetadataItem{
						{
							Payload: &pb.MetadataItem_Header{
								Header: &pb.HeaderMetadata{InspectionName: proto.String("valid")},
							},
						},
					},
				}
				mustWriteKHIChunk(t, writer, khifilev6.ChunkTypeMetadata, metadata)
				buf.Write([]byte{0x10, 0x00, 0x00, 0x00})
				return mustNewKHIReader(t, &buf)
			},
			wantChunks: 1,
			wantErr:    true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			r := tc.setup(t)
			var gotChunks []*pb.MetadataChunk
			var gotErr error

			for chunk, err := range metadataChunks(r) {
				if err != nil {
					gotErr = err
					break
				}
				gotChunks = append(gotChunks, chunk)
				if tc.stopAfter > 0 && len(gotChunks) >= tc.stopAfter {
					break
				}
			}

			if (gotErr != nil) != tc.wantErr {
				t.Fatalf("metadataChunks() error = %v, wantErr = %v", gotErr, tc.wantErr)
			}
			if len(gotChunks) != tc.wantChunks {
				t.Errorf("chunk count = %d, want %d", len(gotChunks), tc.wantChunks)
			}
		})
	}
}

func createTestKHIFile(t *testing.T, dir string, metadataItems []*pb.MetadataItem) string {
	t.Helper()
	filePath := filepath.Join(dir, "test.khi")
	file, err := os.Create(filePath)
	if err != nil {
		t.Fatalf("failed to create test file: %v", err)
	}
	defer file.Close()

	writer, err := khifilev6.NewWriter(file)
	if err != nil {
		t.Fatalf("failed to create KHI writer: %v", err)
	}

	if metadataItems != nil {
		metadataChunk := &pb.MetadataChunk{
			Metadata: metadataItems,
		}
		if err := writer.WriteChunk(khifilev6.ChunkTypeMetadata, metadataChunk); err != nil {
			t.Fatalf("failed to write metadata chunk: %v", err)
		}
	}

	return filePath
}

func writeTestFileBytes(t *testing.T, dir string, name string, content []byte) string {
	t.Helper()
	filePath := filepath.Join(dir, name)
	if err := os.WriteFile(filePath, content, 0644); err != nil {
		t.Fatalf("failed to write test file: %v", err)
	}
	return filePath
}

func compressInvalidProtobufChunk(t *testing.T) *khifilev6.RawChunk {
	t.Helper()
	var gzBuf bytes.Buffer
	gz := gzip.NewWriter(&gzBuf)
	if _, err := gz.Write([]byte{0xff, 0xff, 0xff}); err != nil {
		t.Fatalf("failed to write invalid protobuf bytes: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("failed to close gzip writer: %v", err)
	}
	return &khifilev6.RawChunk{
		Type: khifilev6.ChunkTypeMetadata,
		Data: gzBuf.Bytes(),
	}
}

func mustNewKHIWriter(t *testing.T, buf *bytes.Buffer) *khifilev6.Writer {
	t.Helper()
	writer, err := khifilev6.NewWriter(buf)
	if err != nil {
		t.Fatalf("failed to create writer: %v", err)
	}
	return writer
}

func mustWriteKHIChunk(t *testing.T, writer *khifilev6.Writer, chunkType khifilev6.ChunkType, msg proto.Message) {
	t.Helper()
	if err := writer.WriteChunk(chunkType, msg); err != nil {
		t.Fatalf("failed to write chunk type %v: %v", chunkType, err)
	}
}

func mustWriteRawKHIChunk(t *testing.T, writer *khifilev6.Writer, raw *khifilev6.RawChunk) {
	t.Helper()
	if err := writer.WriteRawChunk(raw); err != nil {
		t.Fatalf("failed to write raw chunk: %v", err)
	}
}

func mustNewKHIReader(t *testing.T, buf *bytes.Buffer) *khifilev6.Reader {
	t.Helper()
	reader, err := khifilev6.NewReader(buf)
	if err != nil {
		t.Fatalf("failed to create reader: %v", err)
	}
	return reader
}
