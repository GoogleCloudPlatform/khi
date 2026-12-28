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
	"fmt"
	"io"
	"sync"

	"google.golang.org/protobuf/proto"
)

const (
	// ChunkTypeMetadata identifies chunks containing inspection metadata items.
	ChunkTypeMetadata ChunkType = 1
	// ChunkTypeInternPool identifies chunks containing client-visible interned strings, field sets, and structs.
	ChunkTypeInternPool ChunkType = 2
	// ChunkTypeLog identifies chunks containing log entries.
	ChunkTypeLog ChunkType = 3
	// ChunkTypeTimelineStyle identifies chunks containing timeline style definitions and icon atlas.
	ChunkTypeTimelineStyle ChunkType = 4
	// ChunkTypeTimeline identifies chunks containing timeline hierarchy and item entries.
	ChunkTypeTimeline ChunkType = 5
	// ChunkTypeServerInternPool identifies chunks containing server-only interned strings and structs.
	ChunkTypeServerInternPool ChunkType = 6
	// ChunkTypeMetricCatalog identifies chunks containing client-readable metric definitions and binding templates.
	ChunkTypeMetricCatalog ChunkType = 7
	// ChunkTypeMetricSeries identifies chunks containing server-only metric series and histogram bucket dictionaries.
	ChunkTypeMetricSeries ChunkType = 8
	// ChunkTypeMetricData identifies chunks containing server-only metric point batches.
	ChunkTypeMetricData ChunkType = 9
)

var (
	// MagicBytes are the first 3 bytes of a KHI file ("KHI").
	MagicBytes = []byte{'K', 'H', 'I'}
	// Version is the supported version of the KHI file format.
	Version = byte(0x06)

	// ErrInvalidMagicBytes indicates that the file header does not start with the KHI magic bytes.
	ErrInvalidMagicBytes = errors.New("invalid magic bytes")
	// ErrUnsupportedVersion indicates that the file format version is not supported.
	ErrUnsupportedVersion = errors.New("unsupported version")
	// ErrDecompressedChunkTooLarge indicates that a decompressed chunk exceeds the 64 MiB maximum allowed size.
	ErrDecompressedChunkTooLarge = errors.New("decompressed chunk exceeds maximum allowed size (64MB)")
)

var (
	gzipWriterPool = sync.Pool{
		New: func() any {
			return gzip.NewWriter(io.Discard)
		},
	}
	gzipReaderPool = sync.Pool{
		New: func() any {
			return new(gzip.Reader)
		},
	}
	gzipBufferPool = sync.Pool{
		New: func() any {
			return new(bytes.Buffer)
		},
	}
)

// ChunkType represents the type of a chunk in the KHI file.
type ChunkType uint32

// Writer writes chunks to a KHI v6 file.
// It is safe for concurrent use by multiple goroutines.
type Writer struct {
	w  io.Writer
	mu sync.Mutex
}

// RawChunk represents a parsed chunk container with compressed payload bytes from a KHI v6 file.
type RawChunk struct {
	// Type identifies the kind of data stored in the chunk.
	Type ChunkType
	// Data holds the gzip-compressed protobuf payload bytes.
	Data []byte
}

// Chunk represents a parsed chunk from a KHI v6 file.
type Chunk struct {
	// Type identifies the kind of data stored in the chunk.
	Type ChunkType
	// Data holds the uncompressed protobuf binary payload bytes.
	Data []byte
}

// Reader reads chunks from a KHI v6 file.
type Reader struct {
	r io.Reader
}

// NewWriter creates a new Writer and writes the magic bytes and version.
func NewWriter(w io.Writer) (*Writer, error) {
	header := []byte{MagicBytes[0], MagicBytes[1], MagicBytes[2], Version}
	if _, err := w.Write(header); err != nil {
		return nil, fmt.Errorf("failed to write header: %w", err)
	}
	return &Writer{w: w}, nil
}

// MustNewTestWriter creates a new Writer writing to an in-memory bytes.Buffer for testing purposes.
func MustNewTestWriter() *Writer {
	var buf bytes.Buffer
	w, err := NewWriter(&buf)
	if err != nil {
		panic(err)
	}
	return w
}

// Close closes the underlying writer if it implements io.Closer.
func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if closer, ok := w.w.(io.Closer); ok {
		return closer.Close()
	}
	return nil
}

// WriteRawChunk writes a pre-compressed chunk header and payload directly to the underlying writer.
func (w *Writer) WriteRawChunk(chunk *RawChunk) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	size := uint32(len(chunk.Data))
	var header [8]byte
	binary.LittleEndian.PutUint32(header[0:4], size)
	binary.LittleEndian.PutUint32(header[4:8], uint32(chunk.Type))

	if _, err := w.w.Write(header[:]); err != nil {
		return fmt.Errorf("failed to write chunk header: %w", err)
	}

	if _, err := w.w.Write(chunk.Data); err != nil {
		return fmt.Errorf("failed to write chunk payload: %w", err)
	}

	return nil
}

// WriteChunk serializes the given protobuf message, gzips it, and writes the chunk header and payload.
func (w *Writer) WriteChunk(chunkType ChunkType, message proto.Message) error {
	rawChunk, err := CompressChunk(chunkType, message)
	if err != nil {
		return err
	}
	return w.WriteRawChunk(rawChunk)
}

// WriteGenerator consumes the ChunkGenerator and writes all generated chunks sequentially.
func (w *Writer) WriteGenerator(gen ChunkGenerator) error {
	defer gen.Close()
	chunkType := gen.ChunkType()
	for {
		msg, err := gen.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("generator error for type %d: %w", chunkType, err)
		}
		if err := w.WriteChunk(chunkType, msg); err != nil {
			return err
		}
	}
}

// DecompressWith decompresses the gzip payload using pooled resources and passes the uncompressed byte slice
// to the callback. The buffer is recycled once the callback returns.
// Returns an error wrapping ErrDecompressedChunkTooLarge if the uncompressed payload exceeds 64 MiB.
func (rc *RawChunk) DecompressWith(fn func(data []byte) error) error {
	gr := gzipReaderPool.Get().(*gzip.Reader)
	if err := gr.Reset(bytes.NewReader(rc.Data)); err != nil {
		// If reset fails on uninitialized reader, create a fresh reader
		fresh, newErr := gzip.NewReader(bytes.NewReader(rc.Data))
		if newErr != nil {
			return fmt.Errorf("failed to create gzip reader: %w", newErr)
		}
		gr = fresh
	}
	defer func() {
		_ = gr.Close()
		gzipReaderPool.Put(gr)
	}()

	buf := gzipBufferPool.Get().(*bytes.Buffer)
	buf.Reset()
	defer func() {
		// Only retain buffers up to 32MB in the pool to prevent memory pinning
		if buf.Cap() <= 32*1024*1024 {
			gzipBufferPool.Put(buf)
		}
	}()

	const maxUncompressedSize = 64 * 1024 * 1024 // 64 MiB Protobuf single-message parser limit.
	if _, err := io.Copy(buf, io.LimitReader(gr, maxUncompressedSize+1)); err != nil {
		return fmt.Errorf("failed to decompress payload: %w", err)
	}
	if buf.Len() > maxUncompressedSize {
		return fmt.Errorf("failed to decompress chunk type %d: %w", rc.Type, ErrDecompressedChunkTooLarge)
	}

	return fn(buf.Bytes())
}

// Decompress decompresses the gzip payload and returns a Chunk with uncompressed protobuf data.
func (rc *RawChunk) Decompress() (*Chunk, error) {
	var chunk *Chunk
	err := rc.DecompressWith(func(data []byte) error {
		uncompressed := make([]byte, len(data))
		copy(uncompressed, data)
		chunk = &Chunk{
			Type: rc.Type,
			Data: uncompressed,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return chunk, nil
}

// NewReader reads and validates the file header.
func NewReader(r io.Reader) (*Reader, error) {
	var header [4]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return nil, fmt.Errorf("failed to read header: %w", err)
	}

	if header[0] != MagicBytes[0] || header[1] != MagicBytes[1] || header[2] != MagicBytes[2] {
		return nil, ErrInvalidMagicBytes
	}

	if header[3] != Version {
		return nil, ErrUnsupportedVersion
	}

	return &Reader{r: r}, nil
}

// NextRawChunk reads the next chunk header and returns the raw compressed payload without decompressing it.
// Returns io.EOF if no more chunks are available.
func (r *Reader) NextRawChunk() (*RawChunk, error) {
	// 1. Read chunk header (Size, Type)
	var header [8]byte
	if _, err := io.ReadFull(r.r, header[:]); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, err // Return native EOF/UnexpectedEOF for natural termination/truncation
		}
		return nil, fmt.Errorf("failed to read chunk header: %w", err)
	}

	size := binary.LittleEndian.Uint32(header[0:4])
	chunkType := ChunkType(binary.LittleEndian.Uint32(header[4:8]))

	// 2. Read compressed payload
	const maxChunkSize = 64 * 1024 * 1024 // 64MB hard limit based on Protobuf constraints
	if size > maxChunkSize {
		return nil, fmt.Errorf("chunk size %d exceeds safety limit (64MB)", size)
	}
	payload := make([]byte, size)
	if _, err := io.ReadFull(r.r, payload); err != nil {
		return nil, fmt.Errorf("failed to read chunk payload: %w", err)
	}

	return &RawChunk{
		Type: chunkType,
		Data: payload,
	}, nil
}

// NextChunk reads the next chunk size and type, decompresses the payload, and returns it.
// Returns io.EOF if no more chunks are available.
func (r *Reader) NextChunk() (*Chunk, error) {
	rawChunk, err := r.NextRawChunk()
	if err != nil {
		return nil, err
	}
	return rawChunk.Decompress()
}

// CompressChunk serializes and gzip-compresses the given protobuf message into a RawChunk.
func CompressChunk(chunkType ChunkType, message proto.Message) (*RawChunk, error) {
	b, err := proto.Marshal(message)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal proto message: %w", err)
	}

	buf := gzipBufferPool.Get().(*bytes.Buffer)
	buf.Reset()
	defer func() {
		if buf.Cap() <= 32*1024*1024 {
			gzipBufferPool.Put(buf)
		}
	}()

	gw := gzipWriterPool.Get().(*gzip.Writer)
	gw.Reset(buf)
	defer func() {
		gw.Reset(io.Discard)
		gzipWriterPool.Put(gw)
	}()

	if _, err := gw.Write(b); err != nil {
		return nil, fmt.Errorf("failed to compress payload: %w", err)
	}
	if err := gw.Close(); err != nil {
		return nil, fmt.Errorf("failed to close gzip writer: %w", err)
	}

	const maxChunkSize = 64 * 1024 * 1024 // 64MB hard limit based on Protobuf constraints
	if buf.Len() > maxChunkSize {
		return nil, fmt.Errorf("payload size %d exceeds maximum allowed chunk size (64MB)", buf.Len())
	}

	return &RawChunk{
		Type: chunkType,
		Data: bytes.Clone(buf.Bytes()),
	}, nil
}
