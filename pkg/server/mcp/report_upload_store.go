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
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	// DefaultReportUploadTTL defines how long an issued report upload URL and its stored Markdown report remain valid.
	DefaultReportUploadTTL = 30 * time.Minute
	// DefaultMaxReportUploadBytes defines the maximum size of a single uploaded Markdown report in bytes.
	DefaultMaxReportUploadBytes int64 = 4 * 1024 * 1024

	defaultMaxReportUploadStoreBytes int64 = 64 * 1024 * 1024
	defaultMaxReportUploadEntries          = 256
	reportUploadStatusUploaded             = "UPLOADED"
)

var (
	// ErrUnknownReportUpload indicates that a report upload token or ID was never issued, was already claimed, or was evicted.
	ErrUnknownReportUpload = errors.New("unknown report upload")
	// ErrExpiredReportUpload indicates that a report upload URL or stored report was accessed at or after its expiration time.
	ErrExpiredReportUpload = errors.New("report upload has expired")
	// ErrPendingReportUpload indicates that a report upload ID exists but no Markdown report has been uploaded to its URL yet.
	ErrPendingReportUpload = errors.New("report upload is pending")
)

// ReportUploadGrant describes an issued one-time upload URL and its report artifact handle.
type ReportUploadGrant struct {
	// ReportUploadID is the artifact identifier passed to validate_report after uploading the Markdown file.
	ReportUploadID string
	// URL is the one-time HTTP PUT address that accepts the Markdown report body.
	URL string
	// MaxSizeBytes is the largest report size in bytes accepted by the upload URL.
	MaxSizeBytes int64
	// ExpiresAt is the UTC timestamp at or after which the upload URL and stored report expire.
	ExpiresAt time.Time
}

// ReportUploadStore manages short-lived one-time HTTP PUT report upload URLs and stores uploaded Markdown reports in memory for validate_report.
type ReportUploadStore struct {
	baseURL       string
	maxSizeBytes  int64
	maxTotalBytes int64
	maxEntries    int
	ttl           time.Duration
	now           func() time.Time

	mu              sync.Mutex
	nextSeq         uint64
	totalBytes      int64
	entriesByID     map[string]*reportUploadEntry
	idByUploadToken map[string]string
}

type reportUploadEntry struct {
	reportUploadID string
	uploadToken    string
	content        string
	sizeBytes      int64
	uploaded       bool
	expiresAt      time.Time
	lastAccessSeq  uint64
}

type reportUploadResponse struct {
	ReportUploadID string `json:"reportUploadId"`
	Status         string `json:"status"`
	SizeBytes      int64  `json:"sizeBytes"`
}

type reportUploadErrorResponse struct {
	Error string `json:"error"`
}

// NewReportUploadStore returns a ReportUploadStore whose issued upload URLs append a random upload token to baseURL.
//
// baseURL must end with the route path mapped to ServeUpload, including the trailing slash.
func NewReportUploadStore(baseURL string, maxSizeBytes int64, ttl time.Duration) *ReportUploadStore {
	return &ReportUploadStore{
		baseURL:         baseURL,
		maxSizeBytes:    maxSizeBytes,
		maxTotalBytes:   max(defaultMaxReportUploadStoreBytes, maxSizeBytes),
		maxEntries:      defaultMaxReportUploadEntries,
		ttl:             ttl,
		now:             time.Now,
		entriesByID:     make(map[string]*reportUploadEntry),
		idByUploadToken: make(map[string]string),
	}
}

// Issue registers a new pending report upload grant and returns its one-time PUT URL and reportUploadId.
func (s *ReportUploadStore) Issue() ReportUploadGrant {
	reportUploadID := rand.Text()
	uploadToken := rand.Text()
	now := s.now().UTC()
	expiresAt := now.Add(s.ttl)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepExpiredLocked(now)
	for len(s.entriesByID) >= s.maxEntries {
		s.evictOldestLocked(false)
	}
	s.nextSeq++
	s.entriesByID[reportUploadID] = &reportUploadEntry{
		reportUploadID: reportUploadID,
		uploadToken:    uploadToken,
		expiresAt:      expiresAt,
		lastAccessSeq:  s.nextSeq,
	}
	s.idByUploadToken[uploadToken] = reportUploadID

	return ReportUploadGrant{
		ReportUploadID: reportUploadID,
		URL:            s.baseURL + uploadToken,
		MaxSizeBytes:   s.maxSizeBytes,
		ExpiresAt:      expiresAt,
	}
}

// Lookup returns the stored Markdown report for reportUploadID while keeping unexpired uploads readable across repeated calls.
func (s *ReportUploadStore) Lookup(reportUploadID string) (string, error) {
	now := s.now().UTC()

	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.sweepExpiredLocked(now)

	entry, found := s.entriesByID[reportUploadID]
	if !found {
		return "", ErrUnknownReportUpload
	}
	if !now.Before(entry.expiresAt) {
		return "", ErrExpiredReportUpload
	}
	if !entry.uploaded {
		return "", ErrPendingReportUpload
	}
	s.nextSeq++
	entry.lastAccessSeq = s.nextSeq
	return entry.content, nil
}

// ServeUpload stores the UTF-8 Markdown request body sent to the one-time uploadToken URL.
func (s *ReportUploadStore) ServeUpload(w http.ResponseWriter, r *http.Request, uploadToken string) {
	// Check declared Content-Length before claiming uploadToken so empty or oversized requests leave the URL usable.
	if r.ContentLength == 0 {
		writeReportUploadJSON(r.Context(), w, http.StatusBadRequest, reportUploadErrorResponse{Error: "the report is empty"})
		return
	}
	if r.ContentLength > s.maxSizeBytes {
		writeReportUploadJSON(r.Context(), w, http.StatusRequestEntityTooLarge, reportUploadErrorResponse{
			Error: fmt.Sprintf("the report is %d bytes, which exceeds the limit of %d bytes", r.ContentLength, s.maxSizeBytes),
		})
		return
	}

	reportUploadID, err := s.claimUploadToken(uploadToken)
	if err != nil {
		writeReportUploadError(r.Context(), w, err)
		return
	}

	content, errStatus, errMsg := s.readAndValidateBody(r)
	if errStatus != 0 {
		writeReportUploadJSON(r.Context(), w, errStatus, reportUploadErrorResponse{Error: errMsg})
		return
	}

	if err := s.storeContent(reportUploadID, content); err != nil {
		writeReportUploadError(r.Context(), w, err)
		return
	}

	writeReportUploadJSON(r.Context(), w, http.StatusOK, reportUploadResponse{
		ReportUploadID: reportUploadID,
		Status:         reportUploadStatusUploaded,
		SizeBytes:      int64(len(content)),
	})
}

// claimUploadToken consumes uploadToken so the PUT URL accepts at most one upload attempt and returns its reportUploadId.
func (s *ReportUploadStore) claimUploadToken(uploadToken string) (string, error) {
	now := s.now().UTC()

	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.sweepExpiredLocked(now)

	reportUploadID, found := s.idByUploadToken[uploadToken]
	if !found {
		return "", ErrUnknownReportUpload
	}
	entry := s.entriesByID[reportUploadID]
	if !now.Before(entry.expiresAt) {
		return "", ErrExpiredReportUpload
	}
	delete(s.idByUploadToken, uploadToken)
	s.nextSeq++
	entry.lastAccessSeq = s.nextSeq
	return reportUploadID, nil
}

// readAndValidateBody reads up to maxSizeBytes+1 bytes from r.Body and validates completeness, UTF-8 encoding, and non-whitespace content.
func (s *ReportUploadStore) readAndValidateBody(r *http.Request) (string, int, string) {
	body, err := io.ReadAll(io.LimitReader(r.Body, s.maxSizeBytes+1))
	if err != nil {
		return "", http.StatusBadRequest, fmt.Sprintf("failed to read the report: %v", err)
	}
	if int64(len(body)) > s.maxSizeBytes {
		return "", http.StatusRequestEntityTooLarge, fmt.Sprintf("the report exceeds the limit of %d bytes", s.maxSizeBytes)
	}
	if len(body) == 0 {
		return "", http.StatusBadRequest, "the report is empty"
	}
	// len(body) >= 1 here, so int64(len(body)) < r.ContentLength holds only when Content-Length is positive and exceeds received bytes.
	if int64(len(body)) < r.ContentLength {
		return "", http.StatusBadRequest, "request body ended before Content-Length bytes were received"
	}
	if !utf8.Valid(body) {
		return "", http.StatusBadRequest, "the report must be valid UTF-8 text"
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return "", http.StatusBadRequest, "the report must not be whitespace-only"
	}
	return string(body), 0, ""
}

// storeContent saves content under reportUploadID while enforcing expiration and the total in-memory byte budget.
func (s *ReportUploadStore) storeContent(reportUploadID string, content string) error {
	now := s.now().UTC()

	s.mu.Lock()
	defer s.mu.Unlock()

	entry, found := s.entriesByID[reportUploadID]
	if !found {
		return ErrUnknownReportUpload
	}
	if !now.Before(entry.expiresAt) {
		s.sweepExpiredLocked(now)
		return ErrExpiredReportUpload
	}
	s.sweepExpiredLocked(now)

	sizeBytes := int64(len(content))
	for s.totalBytes+sizeBytes > s.maxTotalBytes {
		s.evictOldestLocked(true)
	}
	entry.content = content
	entry.sizeBytes = sizeBytes
	entry.uploaded = true
	s.nextSeq++
	entry.lastAccessSeq = s.nextSeq
	s.totalBytes += sizeBytes
	return nil
}

// sweepExpiredLocked deletes all entries whose expiration time is at or before now.
func (s *ReportUploadStore) sweepExpiredLocked(now time.Time) {
	for _, entry := range s.entriesByID {
		if !now.Before(entry.expiresAt) {
			s.deleteEntryLocked(entry)
		}
	}
}

// evictOldestLocked removes the least-recently-used entry, optionally restricting to entries holding uploaded bytes.
// Callers must ensure at least one matching entry exists before calling.
func (s *ReportUploadStore) evictOldestLocked(requireStoredBytes bool) {
	var victim *reportUploadEntry
	for _, entry := range s.entriesByID {
		if requireStoredBytes && entry.sizeBytes == 0 {
			continue
		}
		if victim == nil || entry.lastAccessSeq < victim.lastAccessSeq {
			victim = entry
		}
	}
	s.deleteEntryLocked(victim)
}

// deleteEntryLocked removes entry from both lookup maps and adjusts totalBytes.
func (s *ReportUploadStore) deleteEntryLocked(entry *reportUploadEntry) {
	delete(s.entriesByID, entry.reportUploadID)
	delete(s.idByUploadToken, entry.uploadToken)
	s.totalBytes -= entry.sizeBytes
}

func writeReportUploadError(ctx context.Context, w http.ResponseWriter, err error) {
	if errors.Is(err, ErrExpiredReportUpload) {
		writeReportUploadJSON(ctx, w, http.StatusGone, reportUploadErrorResponse{
			Error: "report upload URL has expired. Request a new upload URL.",
		})
		return
	}
	writeReportUploadJSON(ctx, w, http.StatusNotFound, reportUploadErrorResponse{
		Error: "unknown report upload URL. Request a new upload URL.",
	})
}

func writeReportUploadJSON(ctx context.Context, w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.WarnContext(ctx, "failed to write MCP report upload response", "error", err)
	}
}
