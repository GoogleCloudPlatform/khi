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

package khifilev6

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"io"
	"testing"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/testing/protocmp"
	"google.golang.org/protobuf/types/known/structpb"

	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
)

func TestWriter_Header(t *testing.T) {
	var buf bytes.Buffer
	_, err := NewWriter(&buf)
	if err != nil {
		t.Fatalf("NewWriter returned error: %v", err)
	}

	expected := []byte{'K', 'H', 'I', 0x06}
	if !bytes.Equal(buf.Bytes(), expected) {
		t.Errorf("Header mismatch, got: %v, want: %v", buf.Bytes(), expected)
	}
}

func TestReader_ValidHeader(t *testing.T) {
	buf := bytes.NewBuffer([]byte{'K', 'H', 'I', 0x06})
	_, err := NewReader(buf)
	if err != nil {
		t.Errorf("NewReader returned unexpected error: %v", err)
	}
}

func TestReader_InvalidMagicBytes(t *testing.T) {
	buf := bytes.NewBuffer([]byte{'K', 'H', 'A', 0x06})
	_, err := NewReader(buf)
	if !errors.Is(err, ErrInvalidMagicBytes) {
		t.Errorf("Expected ErrInvalidMagicBytes, got: %v", err)
	}
}

func TestReader_UnsupportedVersion(t *testing.T) {
	buf := bytes.NewBuffer([]byte{'K', 'H', 'I', 0x07})
	_, err := NewReader(buf)
	if !errors.Is(err, ErrUnsupportedVersion) {
		t.Errorf("Expected ErrUnsupportedVersion, got: %v", err)
	}
}

func TestWriter_WriteChunk_Format(t *testing.T) {
	var buf bytes.Buffer
	w, err := NewWriter(&buf)
	if err != nil {
		t.Fatalf("NewWriter returned error: %v", err)
	}

	msg := &structpb.Struct{
		Fields: map[string]*structpb.Value{
			"test": {Kind: &structpb.Value_StringValue{StringValue: "value"}},
		},
	}
	err = w.WriteChunk(ChunkTypeMetadata, msg)
	if err != nil {
		t.Fatalf("WriteChunk returned error: %v", err)
	}

	b := buf.Bytes()
	if len(b) < 12 {
		t.Fatalf("Buffer too short")
	}

	// First 4 bytes are header
	// Next 4 bytes are size
	size := binary.LittleEndian.Uint32(b[4:8])
	if int(size) != len(b)-12 {
		t.Errorf("Size mismatch. Expected %d, got %d", len(b)-12, size)
	}

	// Next 4 bytes are type
	chunkType := binary.LittleEndian.Uint32(b[8:12])
	if chunkType != uint32(ChunkTypeMetadata) {
		t.Errorf("ChunkType mismatch. Expected %d, got %d", ChunkTypeMetadata, chunkType)
	}

	// Verify it's a valid gzip stream
	payload := b[12:]
	gr, err := gzip.NewReader(bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("Failed to create gzip reader for payload: %v", err)
	}
	defer gr.Close()

	uncompressed, err := io.ReadAll(gr)
	if err != nil {
		t.Fatalf("Failed to decompress payload: %v", err)
	}

	var parsed structpb.Struct
	if err := proto.Unmarshal(uncompressed, &parsed); err != nil {
		t.Fatalf("Failed to unmarshal decompressed payload: %v", err)
	}

	if diff := cmp.Diff(msg, &parsed, protocmp.Transform()); diff != "" {
		t.Errorf("Unmarshaled proto differs from original (-want +got):\n%s", diff)
	}
}

func TestReader_EOF(t *testing.T) {
	buf := bytes.NewBuffer([]byte{'K', 'H', 'I', 0x06})
	r, _ := NewReader(buf)
	_, err := r.NextChunk()
	if !errors.Is(err, io.EOF) {
		t.Errorf("Expected io.EOF, got %v", err)
	}
}

func TestReader_IncompleteChunk(t *testing.T) {
	// Provide valid header + chunk size 10 + chunk type 1 + only 2 bytes payload
	buf := bytes.NewBuffer([]byte{'K', 'H', 'I', 0x06, 10, 0, 0, 0, 1, 0, 0, 0, 0, 0})
	r, _ := NewReader(buf)
	_, err := r.NextChunk()
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("Expected io.ErrUnexpectedEOF, got %v", err)
	}
}

func TestContainer_WriteAndRead_E2E(t *testing.T) {
	var buf bytes.Buffer
	w, err := NewWriter(&buf)
	if err != nil {
		t.Fatalf("NewWriter returned error: %v", err)
	}

	chunks := []struct {
		ctype ChunkType
		msg   proto.Message
	}{
		{
			ctype: ChunkTypeMetadata,
			msg: &structpb.Struct{
				Fields: map[string]*structpb.Value{"id": {Kind: &structpb.Value_NumberValue{NumberValue: 1}}},
			},
		},
		{
			ctype: ChunkTypeLog,
			msg: &structpb.Struct{
				Fields: map[string]*structpb.Value{"log": {Kind: &structpb.Value_StringValue{StringValue: "hello"}}},
			},
		},
	}

	for _, c := range chunks {
		if err := w.WriteChunk(c.ctype, c.msg); err != nil {
			t.Fatalf("WriteChunk failed: %v", err)
		}
	}

	r, err := NewReader(&buf)
	if err != nil {
		t.Fatalf("NewReader returned error: %v", err)
	}

	for i, c := range chunks {
		parsed, err := r.NextChunk()
		if err != nil {
			t.Fatalf("NextChunk #%d returned error: %v", i, err)
		}

		if parsed.Type != c.ctype {
			t.Errorf("Chunk #%d Type mismatch. got %d, want %d", i, parsed.Type, c.ctype)
		}

		var parsedMsg structpb.Struct
		if err := proto.Unmarshal(parsed.Data, &parsedMsg); err != nil {
			t.Fatalf("Chunk #%d Unmarshal failed: %v", i, err)
		}

		if diff := cmp.Diff(c.msg, &parsedMsg, protocmp.Transform()); diff != "" {
			t.Errorf("Chunk #%d payload differs (-want +got):\n%s", i, diff)
		}
	}

	// Should EOF now
	_, err = r.NextChunk()
	if !errors.Is(err, io.EOF) {
		t.Errorf("Expected EOF at the end, got: %v", err)
	}
}

func TestContainer_NextRawChunk_And_Decompress(t *testing.T) {
	testCases := []struct {
		name      string
		chunkType ChunkType
		message   proto.Message
	}{
		{
			name:      "metadata chunk",
			chunkType: ChunkTypeMetadata,
			message: &structpb.Struct{
				Fields: map[string]*structpb.Value{"key": {Kind: &structpb.Value_StringValue{StringValue: "meta"}}},
			},
		},
		{
			name:      "log chunk",
			chunkType: ChunkTypeLog,
			message: &structpb.Struct{
				Fields: map[string]*structpb.Value{"message": {Kind: &structpb.Value_StringValue{StringValue: "log entry"}}},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			w, err := NewWriter(&buf)
			if err != nil {
				t.Fatalf("NewWriter returned error: %v", err)
			}
			if err := w.WriteChunk(tc.chunkType, tc.message); err != nil {
				t.Fatalf("WriteChunk returned error: %v", err)
			}

			r, err := NewReader(&buf)
			if err != nil {
				t.Fatalf("NewReader returned error: %v", err)
			}

			rawChunk, err := r.NextRawChunk()
			if err != nil {
				t.Fatalf("NextRawChunk returned error: %v", err)
			}
			if rawChunk.Type != tc.chunkType {
				t.Errorf("NextRawChunk() Type = %d, want %d", rawChunk.Type, tc.chunkType)
			}
			if len(rawChunk.Data) == 0 {
				t.Errorf("NextRawChunk() Data is empty")
			}

			decompressed, err := rawChunk.Decompress()
			if err != nil {
				t.Fatalf("Decompress returned error: %v", err)
			}
			if decompressed.Type != tc.chunkType {
				t.Errorf("Decompress() Type = %d, want %d", decompressed.Type, tc.chunkType)
			}

			var gotMsg structpb.Struct
			if err := proto.Unmarshal(decompressed.Data, &gotMsg); err != nil {
				t.Fatalf("Unmarshal decompressed data failed: %v", err)
			}
			if diff := cmp.Diff(tc.message, &gotMsg, protocmp.Transform()); diff != "" {
				t.Errorf("Decompressed proto mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestContainer_MetricChunksAndTimelineRoundTrip verifies WriteChunk/NextChunk round-tripping for metric chunks 7-9 and TimelineItems with and without metric attachments.
func TestContainer_MetricChunksAndTimelineRoundTrip(t *testing.T) {
	testCases := []struct {
		name          string
		chunkType     ChunkType
		input         proto.Message
		newMessage    func() proto.Message
		wantChunkType ChunkType
		want          proto.Message
	}{
		// Round-trips ChunkTypeMetricCatalog (7) with metric definitions and binding templates.
		{
			name:      "metric catalog chunk (type 7)",
			chunkType: ChunkTypeMetricCatalog,
			input: &pb.MetricCatalogChunk{
				Definitions: []*pb.MetricDefinition{
					{
						MetricId:               proto.Uint32(1),
						MetricTypeStringId:     proto.Uint32(10),
						DisplayNameStringId:    proto.Uint32(11),
						SourceProviderStringId: proto.Uint32(12),
						ResourceTypeStringId:   proto.Uint32(13),
						Kind:                   pb.MetricKind_METRIC_KIND_CUMULATIVE.Enum(),
						ValueType:              pb.MetricValueType_METRIC_VALUE_TYPE_DOUBLE.Enum(),
						UnitStringId:           proto.Uint32(14),
						SamplePeriodNs:         proto.Int64(60_000_000_000),
						LabelKeyStringIds:      []uint32{20, 21},
					},
				},
				Templates: []*pb.MetricBindingTemplate{
					{
						TemplateId:                 proto.Uint32(100),
						MetricId:                   proto.Uint32(1),
						DefaultGroupByKeyStringIds: []uint32{20},
						DefaultTransform:           pb.MetricTransform_METRIC_TRANSFORM_RATE.Enum(),
						DefaultReducer:             pb.MetricReducer_METRIC_REDUCER_SUM.Enum(),
						Visualization:              pb.MetricVisualizationType_METRIC_VISUALIZATION_TYPE_LINE.Enum(),
						DisplayUnitStringId:        proto.Uint32(15),
						ZeroBasedYAxis:             proto.Bool(true),
					},
				},
			},
			newMessage:    func() proto.Message { return &pb.MetricCatalogChunk{} },
			wantChunkType: ChunkType(7),
			want: &pb.MetricCatalogChunk{
				Definitions: []*pb.MetricDefinition{
					{
						MetricId:               proto.Uint32(1),
						MetricTypeStringId:     proto.Uint32(10),
						DisplayNameStringId:    proto.Uint32(11),
						SourceProviderStringId: proto.Uint32(12),
						ResourceTypeStringId:   proto.Uint32(13),
						Kind:                   pb.MetricKind_METRIC_KIND_CUMULATIVE.Enum(),
						ValueType:              pb.MetricValueType_METRIC_VALUE_TYPE_DOUBLE.Enum(),
						UnitStringId:           proto.Uint32(14),
						SamplePeriodNs:         proto.Int64(60_000_000_000),
						LabelKeyStringIds:      []uint32{20, 21},
					},
				},
				Templates: []*pb.MetricBindingTemplate{
					{
						TemplateId:                 proto.Uint32(100),
						MetricId:                   proto.Uint32(1),
						DefaultGroupByKeyStringIds: []uint32{20},
						DefaultTransform:           pb.MetricTransform_METRIC_TRANSFORM_RATE.Enum(),
						DefaultReducer:             pb.MetricReducer_METRIC_REDUCER_SUM.Enum(),
						Visualization:              pb.MetricVisualizationType_METRIC_VISUALIZATION_TYPE_LINE.Enum(),
						DisplayUnitStringId:        proto.Uint32(15),
						ZeroBasedYAxis:             proto.Bool(true),
					},
				},
			},
		},
		// Round-trips ChunkTypeMetricSeries (8) with all BucketOptions variants and series label-value dictionaries.
		{
			name:      "metric series chunk (type 8)",
			chunkType: ChunkTypeMetricSeries,
			input: &pb.MetricSeriesChunk{
				BucketOptions: []*pb.BucketOptions{
					{
						BucketOptionsId: proto.Uint32(1),
						Options: &pb.BucketOptions_Linear{
							Linear: &pb.LinearBuckets{
								NumFiniteBuckets: proto.Int32(10),
								Width:            proto.Float64(0.5),
								Offset:           proto.Float64(1.0),
							},
						},
					},
					{
						BucketOptionsId: proto.Uint32(2),
						Options: &pb.BucketOptions_Exponential{
							Exponential: &pb.ExponentialBuckets{
								NumFiniteBuckets: proto.Int32(8),
								GrowthFactor:     proto.Float64(2.0),
								Scale:            proto.Float64(0.01),
							},
						},
					},
					{
						BucketOptionsId: proto.Uint32(3),
						Options: &pb.BucketOptions_Explicit{
							Explicit: &pb.ExplicitBuckets{
								Bounds: []float64{0.1, 0.5, 1.0, 5.0},
							},
						},
					},
				},
				Series: []*pb.MetricSeries{
					{
						SeriesId:            proto.Uint32(7),
						MetricId:            proto.Uint32(1),
						LabelValueStringIds: []uint32{0x80000001, 0},
						PointCount:          proto.Uint64(42),
						MinEndTimeNs:        proto.Int64(1_700_000_000_000_000_000),
						MaxEndTimeNs:        proto.Int64(1_700_003_600_000_000_000),
					},
				},
			},
			newMessage:    func() proto.Message { return &pb.MetricSeriesChunk{} },
			wantChunkType: ChunkType(8),
			want: &pb.MetricSeriesChunk{
				BucketOptions: []*pb.BucketOptions{
					{
						BucketOptionsId: proto.Uint32(1),
						Options: &pb.BucketOptions_Linear{
							Linear: &pb.LinearBuckets{
								NumFiniteBuckets: proto.Int32(10),
								Width:            proto.Float64(0.5),
								Offset:           proto.Float64(1.0),
							},
						},
					},
					{
						BucketOptionsId: proto.Uint32(2),
						Options: &pb.BucketOptions_Exponential{
							Exponential: &pb.ExponentialBuckets{
								NumFiniteBuckets: proto.Int32(8),
								GrowthFactor:     proto.Float64(2.0),
								Scale:            proto.Float64(0.01),
							},
						},
					},
					{
						BucketOptionsId: proto.Uint32(3),
						Options: &pb.BucketOptions_Explicit{
							Explicit: &pb.ExplicitBuckets{
								Bounds: []float64{0.1, 0.5, 1.0, 5.0},
							},
						},
					},
				},
				Series: []*pb.MetricSeries{
					{
						SeriesId:            proto.Uint32(7),
						MetricId:            proto.Uint32(1),
						LabelValueStringIds: []uint32{0x80000001, 0},
						PointCount:          proto.Uint64(42),
						MinEndTimeNs:        proto.Int64(1_700_000_000_000_000_000),
						MaxEndTimeNs:        proto.Int64(1_700_003_600_000_000_000),
					},
				},
			},
		},
		// Round-trips ChunkTypeMetricData (9) with both scalar and CSR distribution series batches.
		{
			name:      "metric data chunk (type 9)",
			chunkType: ChunkTypeMetricData,
			input: &pb.MetricDataChunk{
				ScalarBatches: []*pb.ScalarSeriesBatch{
					{
						SeriesId:         proto.Uint32(7),
						BaseEndTimeNs:    proto.Int64(1_700_000_000_000_000_000),
						EndTimeDeltaNs:   []int64{0, 60_000_000_000},
						BaseStartTimeNs:  proto.Int64(1_699_999_940_000_000_000),
						StartTimeDeltaNs: []int64{0, 60_000_000_000},
						DoubleValues:     []float64{12.5, 18.25},
					},
					{
						SeriesId:       proto.Uint32(8),
						BaseEndTimeNs:  proto.Int64(1_700_000_000_000_000_000),
						EndTimeDeltaNs: []int64{0, 30_000_000_000},
						Int64Values:    []int64{-5, 10},
					},
				},
				DistributionBatches: []*pb.DistributionSeriesBatch{
					{
						SeriesId:         proto.Uint32(9),
						BaseEndTimeNs:    proto.Int64(1_700_000_000_000_000_000),
						EndTimeDeltaNs:   []int64{0},
						BaseStartTimeNs:  proto.Int64(1_699_999_940_000_000_000),
						StartTimeDeltaNs: []int64{0},
						BucketOptionsIds: []uint32{3},
						Counts:           []uint64{5},
						Means:            []float64{1.2},
						NnzBucketOffsets: []uint32{0, 2},
						NnzBucketIndices: []uint32{1, 3},
						NnzBucketCounts:  []uint64{2, 3},
					},
				},
			},
			newMessage:    func() proto.Message { return &pb.MetricDataChunk{} },
			wantChunkType: ChunkType(9),
			want: &pb.MetricDataChunk{
				ScalarBatches: []*pb.ScalarSeriesBatch{
					{
						SeriesId:         proto.Uint32(7),
						BaseEndTimeNs:    proto.Int64(1_700_000_000_000_000_000),
						EndTimeDeltaNs:   []int64{0, 60_000_000_000},
						BaseStartTimeNs:  proto.Int64(1_699_999_940_000_000_000),
						StartTimeDeltaNs: []int64{0, 60_000_000_000},
						DoubleValues:     []float64{12.5, 18.25},
					},
					{
						SeriesId:       proto.Uint32(8),
						BaseEndTimeNs:  proto.Int64(1_700_000_000_000_000_000),
						EndTimeDeltaNs: []int64{0, 30_000_000_000},
						Int64Values:    []int64{-5, 10},
					},
				},
				DistributionBatches: []*pb.DistributionSeriesBatch{
					{
						SeriesId:         proto.Uint32(9),
						BaseEndTimeNs:    proto.Int64(1_700_000_000_000_000_000),
						EndTimeDeltaNs:   []int64{0},
						BaseStartTimeNs:  proto.Int64(1_699_999_940_000_000_000),
						StartTimeDeltaNs: []int64{0},
						BucketOptionsIds: []uint32{3},
						Counts:           []uint64{5},
						Means:            []float64{1.2},
						NnzBucketOffsets: []uint32{0, 2},
						NnzBucketIndices: []uint32{1, 3},
						NnzBucketCounts:  []uint64{2, 3},
					},
				},
			},
		},
		// Preserves backward compatibility for TimelineItems without a metric attachment.
		{
			name:      "timeline chunk without metric attachment (v6 compatibility)",
			chunkType: ChunkTypeTimeline,
			input: &pb.TimelineChunk{
				TimelineItems: []*pb.TimelineItems{
					{
						Id: proto.Uint32(1),
						Events: []*pb.Event{
							{LogId: proto.Uint32(42)},
						},
					},
				},
			},
			newMessage:    func() proto.Message { return &pb.TimelineChunk{} },
			wantChunkType: ChunkType(5),
			want: &pb.TimelineChunk{
				TimelineItems: []*pb.TimelineItems{
					{
						Id: proto.Uint32(1),
						Events: []*pb.Event{
							{LogId: proto.Uint32(42)},
						},
					},
				},
			},
		},
		// Round-trips TimelineItems carrying a TimelineMetricAttachment with EQ label filters.
		{
			name:      "timeline chunk with metric attachment",
			chunkType: ChunkTypeTimeline,
			input: &pb.TimelineChunk{
				TimelineItems: []*pb.TimelineItems{
					{
						Id: proto.Uint32(2),
						Metric: &pb.TimelineMetricAttachment{
							TemplateId: proto.Uint32(100),
							Filters: []*pb.MetricLabelFilter{
								{
									LabelKeyStringId: proto.Uint32(20),
									ValueStringId:    proto.Uint32(30),
								},
							},
						},
					},
				},
			},
			newMessage:    func() proto.Message { return &pb.TimelineChunk{} },
			wantChunkType: ChunkType(5),
			want: &pb.TimelineChunk{
				TimelineItems: []*pb.TimelineItems{
					{
						Id: proto.Uint32(2),
						Metric: &pb.TimelineMetricAttachment{
							TemplateId: proto.Uint32(100),
							Filters: []*pb.MetricLabelFilter{
								{
									LabelKeyStringId: proto.Uint32(20),
									ValueStringId:    proto.Uint32(30),
								},
							},
						},
					},
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			w, err := NewWriter(&buf)
			if err != nil {
				t.Fatalf("NewWriter() unexpected error: %v", err)
			}
			if err := w.WriteChunk(tc.chunkType, tc.input); err != nil {
				t.Fatalf("WriteChunk() unexpected error: %v", err)
			}
			r, err := NewReader(&buf)
			if err != nil {
				t.Fatalf("NewReader() unexpected error: %v", err)
			}

			gotChunk, err := r.NextChunk()

			if err != nil {
				t.Fatalf("NextChunk() unexpected error: %v", err)
			}
			if gotChunk.Type != tc.wantChunkType {
				t.Errorf("NextChunk() Type = %d, want %d", gotChunk.Type, tc.wantChunkType)
			}
			gotMsg := tc.newMessage()
			if err := proto.Unmarshal(gotChunk.Data, gotMsg); err != nil {
				t.Fatalf("proto.Unmarshal() unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.want, gotMsg, protocmp.Transform()); diff != "" {
				t.Errorf("round-tripped proto mismatch (-want +got):\n%s", diff)
			}
			if _, err := r.NextChunk(); !errors.Is(err, io.EOF) {
				t.Errorf("trailing NextChunk() error = %v, want io.EOF", err)
			}
		})
	}
}

// TestRawChunk_DecompressWith_SizeLimit verifies that DecompressWith accepts payloads up to 64 MiB and rejects payloads exceeding 64 MiB with ErrDecompressedChunkTooLarge.
func TestRawChunk_DecompressWith_SizeLimit(t *testing.T) {
	const limitBytes = 64 * 1024 * 1024

	testCases := []struct {
		name             string
		uncompressedSize int
		wantErr          error
		wantCallbackLen  int
		wantCallbacks    int
	}{
		// Accepts a gzip payload whose decompressed size equals the 64 MiB boundary exactly.
		{
			name:             "exact 64 MiB payload succeeds",
			uncompressedSize: limitBytes,
			wantErr:          nil,
			wantCallbackLen:  limitBytes,
			wantCallbacks:    1,
		},
		// Rejects a gzip payload that decompresses to 64 MiB + 1 byte without invoking the callback.
		{
			name:             "64 MiB plus 1 byte payload returns ErrDecompressedChunkTooLarge",
			uncompressedSize: limitBytes + 1,
			wantErr:          ErrDecompressedChunkTooLarge,
			wantCallbackLen:  0,
			wantCallbacks:    0,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			rawChunk := &RawChunk{
				Type: ChunkTypeMetricData,
				Data: gzipZeroBytes(t, tc.uncompressedSize),
			}
			gotCallbacks := 0
			gotLen := 0

			err := rawChunk.DecompressWith(func(data []byte) error {
				gotCallbacks++
				gotLen = len(data)
				return nil
			})

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("DecompressWith() error = %v, want %v", err, tc.wantErr)
			}
			if gotCallbacks != tc.wantCallbacks {
				t.Errorf("callback count = %d, want %d", gotCallbacks, tc.wantCallbacks)
			}
			if gotLen != tc.wantCallbackLen {
				t.Errorf("callback payload len = %d, want %d", gotLen, tc.wantCallbackLen)
			}
		})
	}
}

// gzipZeroBytes compresses n zero bytes into a gzip payload for boundary size tests.
func gzipZeroBytes(t *testing.T, n int) []byte {
	t.Helper()
	var gzBuf bytes.Buffer
	gw, err := gzip.NewWriterLevel(&gzBuf, gzip.BestSpeed)
	if err != nil {
		t.Fatalf("gzip.NewWriterLevel() unexpected error: %v", err)
	}
	zeroChunk := make([]byte, 64*1024)
	remaining := n
	for remaining > 0 {
		writeLen := min(remaining, len(zeroChunk))
		if _, err := gw.Write(zeroChunk[:writeLen]); err != nil {
			t.Fatalf("gzip.Writer.Write() unexpected error: %v", err)
		}
		remaining -= writeLen
	}
	if err := gw.Close(); err != nil {
		t.Fatalf("gzip.Writer.Close() unexpected error: %v", err)
	}
	return gzBuf.Bytes()
}
