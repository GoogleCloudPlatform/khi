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

package mcp

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultAssetTTL defines how long an issued MCP asset URL remains valid.
	DefaultAssetTTL = 30 * time.Minute

	defaultMaxAssetEntries          = 256
	defaultMaxAssetStoreBytes int64 = 128 * 1024 * 1024
)

var (
	// ErrUnknownAsset indicates that an asset token was never issued or has already been removed.
	ErrUnknownAsset = errors.New("unknown asset URL")
	// ErrExpiredAsset indicates that an asset token was accessed after its expiration time.
	ErrExpiredAsset = errors.New("asset URL has expired")
	// ErrAssetTooLarge indicates that a single in-memory asset exceeds the store's total byte limit.
	ErrAssetTooLarge = errors.New("asset exceeds store byte limit")

	_ io.ReadSeekCloser = (*streamReadSeeker)(nil)
)

// StreamableAsset provides on-demand byte streaming and size lookup for large MCP assets
// without buffering their entire payload in memory.
type StreamableAsset interface {
	// Size returns the total size of the asset in bytes.
	Size() (int64, error)
	// OpenRange returns a reader for up to length bytes starting at offset.
	OpenRange(offset, length int64) (io.ReadCloser, error)
}

// AssetGrant describes a short-lived HTTP GET URL issued for an MCP-generated asset.
type AssetGrant struct {
	// URL is the HTTP GET address that serves the stored asset.
	URL string
	// ExpiresAt is the timestamp after which the URL stops serving the asset.
	ExpiresAt time.Time
}

// AssetStore manages short-lived MCP asset URLs backed by in-memory payloads or on-demand streams
// and serves them over HTTP GET and HEAD.
type AssetStore struct {
	baseURL       string
	ttl           time.Duration
	maxEntries    int
	maxTotalBytes int64
	now           func() time.Time

	mu             sync.Mutex
	nextSeq        uint64
	totalBytes     int64
	entriesByToken map[string]*assetEntry
}

type assetEntry struct {
	token            string
	data             []byte
	stream           StreamableAsset
	contentType      string
	extension        string
	downloadFileName string
	expiresAt        time.Time
	lastAccessSeq    uint64
}

type assetErrorResponse struct {
	Error string `json:"error"`
}

type streamReadSeeker struct {
	source   StreamableAsset
	size     int64
	offset   int64
	rc       io.ReadCloser
	rcOffset int64
}

// NewAssetStore returns an AssetStore whose issued URLs append "<token><extension>" to baseURL.
//
// baseURL must end with the route path mapped to ServeAsset, including the trailing slash.
func NewAssetStore(baseURL string, ttl time.Duration) *AssetStore {
	return &AssetStore{
		baseURL:        baseURL,
		ttl:            ttl,
		maxEntries:     defaultMaxAssetEntries,
		maxTotalBytes:  defaultMaxAssetStoreBytes,
		now:            time.Now,
		entriesByToken: make(map[string]*assetEntry),
	}
}

// Issue stores data with its MIME contentType, URL file extension, and optional downloadFileName
// (emitted as Content-Disposition: attachment when non-empty) until the configured TTL elapses.
// Returns ErrAssetTooLarge without evicting existing entries when len(data) exceeds the store byte limit.
func (s *AssetStore) Issue(data []byte, contentType string, extension string, downloadFileName string) (AssetGrant, error) {
	if int64(len(data)) > s.maxTotalBytes {
		return AssetGrant{}, ErrAssetTooLarge
	}
	return s.issueEntry(&assetEntry{
		data:             bytes.Clone(data),
		contentType:      contentType,
		downloadFileName: downloadFileName,
	}, extension), nil
}

// IssueStream registers a stream-backed asset with its MIME contentType, URL file extension,
// and optional downloadFileName (emitted as Content-Disposition: attachment) until the configured TTL elapses.
// Panics if source is nil.
func (s *AssetStore) IssueStream(source StreamableAsset, contentType string, extension string, downloadFileName string) AssetGrant {
	if source == nil {
		panic("mcp: IssueStream requires a non-nil StreamableAsset")
	}
	return s.issueEntry(&assetEntry{
		stream:           source,
		contentType:      contentType,
		downloadFileName: downloadFileName,
	}, extension)
}

// ServeAsset serves the asset stored for fileName over HTTP GET or HEAD.
func (s *AssetStore) ServeAsset(w http.ResponseWriter, r *http.Request, fileName string) {
	entry, err := s.lookup(fileName)
	if err != nil {
		status := http.StatusNotFound
		if errors.Is(err, ErrExpiredAsset) {
			status = http.StatusGone
		}
		writeAssetError(r.Context(), w, status, err.Error())
		return
	}

	if entry.stream != nil {
		s.serveStreamAsset(w, r, entry)
		return
	}

	setAssetResponseHeaders(w, entry)
	w.Header().Set("Content-Length", strconv.Itoa(len(entry.data)))
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	if _, err := w.Write(entry.data); err != nil {
		slog.WarnContext(r.Context(), "failed to write MCP asset response", "error", err)
	}
}

// issueEntry normalizes extension, sweeps expired tokens, enforces entry and in-memory byte LRU limits, and returns its AssetGrant.
// Callers must verify len(entry.data) <= s.maxTotalBytes before calling.
func (s *AssetStore) issueEntry(entry *assetEntry, extension string) AssetGrant {
	if extension != "" && !strings.HasPrefix(extension, ".") {
		extension = "." + extension
	}
	token := rand.Text()
	now := s.now().UTC()
	expiresAt := now.Add(s.ttl)
	sizeBytes := int64(len(entry.data))
	entry.token = token
	entry.extension = extension
	entry.expiresAt = expiresAt

	s.mu.Lock()
	defer s.mu.Unlock()
	// Sweeping expired entries on issue bounds memory growth without a background goroutine.
	s.sweepExpiredLocked(now)
	for len(s.entriesByToken) >= s.maxEntries {
		s.evictOldestLocked(false)
	}
	for s.totalBytes+sizeBytes > s.maxTotalBytes {
		s.evictOldestLocked(true)
	}
	s.nextSeq++
	entry.lastAccessSeq = s.nextSeq
	s.entriesByToken[token] = entry
	s.totalBytes += sizeBytes

	return AssetGrant{
		URL:       s.baseURL + token + extension,
		ExpiresAt: expiresAt,
	}
}

// serveStreamAsset streams a stream-backed asset with Content-Disposition and HTTP Range support.
func (s *AssetStore) serveStreamAsset(w http.ResponseWriter, r *http.Request, entry assetEntry) {
	size, err := entry.stream.Size()
	if err != nil {
		writeStreamAssetError(r.Context(), w, err)
		return
	}
	if size < 0 {
		slog.WarnContext(r.Context(), "MCP stream asset reported negative size", "size", size)
		writeAssetError(r.Context(), w, http.StatusInternalServerError, "failed to read asset")
		return
	}

	rs := newStreamReadSeeker(entry.stream, size)
	defer func() {
		if closeErr := rs.Close(); closeErr != nil {
			slog.WarnContext(r.Context(), "failed to close MCP stream asset reader", "error", closeErr)
		}
	}()

	// Pre-open non-Range GET requests before committing HTTP headers so unreadable backing files return a clean JSON error.
	if r.Method != http.MethodHead && r.Header.Get("Range") == "" && size > 0 {
		if err := rs.openAt(0); err != nil {
			writeStreamAssetError(r.Context(), w, err)
			return
		}
	}

	setAssetResponseHeaders(w, entry)

	if r.Method == http.MethodHead {
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
		w.WriteHeader(http.StatusOK)
		return
	}

	http.ServeContent(w, r, "", time.Time{}, rs)
}

// lookup returns the stored asset for fileName ("<token><extension>") while keeping unexpired entries readable across repeated GET requests.
func (s *AssetStore) lookup(fileName string) (assetEntry, error) {
	token, ext, hasDot := strings.Cut(fileName, ".")
	if token == "" {
		return assetEntry{}, ErrUnknownAsset
	}
	if hasDot {
		ext = "." + ext
	}

	now := s.now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, found := s.entriesByToken[token]
	if !found || entry.extension != ext {
		return assetEntry{}, ErrUnknownAsset
	}
	if !now.Before(entry.expiresAt) {
		s.deleteEntryLocked(entry)
		return assetEntry{}, ErrExpiredAsset
	}
	s.nextSeq++
	entry.lastAccessSeq = s.nextSeq
	return *entry, nil
}

func (s *AssetStore) sweepExpiredLocked(now time.Time) {
	for _, entry := range s.entriesByToken {
		if !now.Before(entry.expiresAt) {
			s.deleteEntryLocked(entry)
		}
	}
}

// evictOldestLocked removes the least-recently-used entry, optionally restricting to entries holding in-memory bytes.
// Callers must ensure at least one matching entry exists before calling.
func (s *AssetStore) evictOldestLocked(requireBufferedBytes bool) {
	var victim *assetEntry
	for _, entry := range s.entriesByToken {
		if requireBufferedBytes && len(entry.data) == 0 {
			continue
		}
		if victim == nil || entry.lastAccessSeq < victim.lastAccessSeq {
			victim = entry
		}
	}
	s.deleteEntryLocked(victim)
}

func (s *AssetStore) deleteEntryLocked(entry *assetEntry) {
	delete(s.entriesByToken, entry.token)
	s.totalBytes -= int64(len(entry.data))
}

func newStreamReadSeeker(source StreamableAsset, size int64) *streamReadSeeker {
	return &streamReadSeeker{
		source: source,
		size:   size,
	}
}

func (r *streamReadSeeker) Read(p []byte) (int, error) {
	if r.offset >= r.size {
		return 0, io.EOF
	}
	if r.rc == nil || r.rcOffset != r.offset {
		if err := r.openAt(r.offset); err != nil {
			return 0, err
		}
	}
	n, err := r.rc.Read(p)
	r.offset += int64(n)
	r.rcOffset += int64(n)
	return n, err
}

func (r *streamReadSeeker) Seek(offset int64, whence int) (int64, error) {
	var next int64
	switch whence {
	case io.SeekStart:
		next = offset
	case io.SeekCurrent:
		next = r.offset + offset
	case io.SeekEnd:
		next = r.size + offset
	default:
		return 0, errors.New("invalid seek whence")
	}
	if next < 0 {
		return 0, errors.New("negative seek position")
	}
	r.offset = next
	return next, nil
}

func (r *streamReadSeeker) Close() error {
	if r.rc == nil {
		return nil
	}
	err := r.rc.Close()
	r.rc = nil
	return err
}

func (r *streamReadSeeker) openAt(offset int64) error {
	if err := r.Close(); err != nil {
		return err
	}
	rc, err := r.source.OpenRange(offset, r.size-offset)
	if err != nil {
		return err
	}
	r.rc = rc
	r.rcOffset = offset
	return nil
}

func setAssetResponseHeaders(w http.ResponseWriter, entry assetEntry) {
	w.Header().Set("Content-Type", entry.contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "sandbox")
	if entry.downloadFileName != "" {
		if disposition := mime.FormatMediaType("attachment", map[string]string{
			"filename": entry.downloadFileName,
		}); disposition != "" {
			w.Header().Set("Content-Disposition", disposition)
		}
	}
}

func writeAssetError(ctx context.Context, w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(assetErrorResponse{
		Error: msg,
	}); err != nil {
		slog.WarnContext(ctx, "failed to write MCP asset error response", "error", err)
	}
}

func writeStreamAssetError(ctx context.Context, w http.ResponseWriter, err error) {
	if errors.Is(err, os.ErrNotExist) {
		writeAssetError(ctx, w, http.StatusNotFound, "asset file not found")
		return
	}
	slog.WarnContext(ctx, "failed to read MCP stream asset", "error", err)
	writeAssetError(ctx, w, http.StatusInternalServerError, "failed to read asset")
}
