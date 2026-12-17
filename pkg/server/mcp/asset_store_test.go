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
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

const testAssetBaseURL = "http://127.0.0.1:8080/api/v1/mcp-assets/"

type memoryStreamableAsset struct {
	data         []byte
	sizeOverride *int64
	sizeErr      error
	openErr      error

	mu         sync.Mutex
	openCount  int
	closeCount int
	openRanges [][2]int64
}

type trackedReadCloser struct {
	reader  io.Reader
	onClose func()
}

// TestAssetStore_Issue verifies buffered asset URL issuance, TTL expiration timestamp, and defensive copying of caller bytes.
func TestAssetStore_Issue(t *testing.T) {
	store := NewAssetStore(testAssetBaseURL, time.Hour)
	inputPNG := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
	before := time.Now()

	grant, err := store.Issue(inputPNG, "image/png", ".png", "")
	if err != nil {
		t.Fatalf("Issue() unexpected error = %v", err)
	}

	fileName, found := strings.CutPrefix(grant.URL, testAssetBaseURL)
	if !found {
		t.Fatalf("Issue().URL = %q, want prefix %q", grant.URL, testAssetBaseURL)
	}
	token, hasExt := strings.CutSuffix(fileName, ".png")
	if !hasExt || token == "" {
		t.Fatalf("Issue() file name = %q, want non-empty <token>.png", fileName)
	}
	if grant.ExpiresAt.Before(before.Add(time.Hour)) {
		t.Errorf("Issue().ExpiresAt = %v, want at least %v", grant.ExpiresAt, before.Add(time.Hour))
	}

	// Mutating the caller slice must not alter the stored asset payload.
	inputPNG[0] = 0x00
	gotEntry, err := store.lookup(fileName)
	if err != nil {
		t.Fatalf("lookup() unexpected error = %v", err)
	}
	wantBytes := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
	if diff := cmp.Diff(wantBytes, gotEntry.data); diff != "" {
		t.Errorf("lookup() bytes mismatch (-want +got):\n%s", diff)
	}
}

// TestAssetStore_IssueReturnsDistinctURLs verifies repeated Issue calls on identical payloads produce unique URLs.
func TestAssetStore_IssueReturnsDistinctURLs(t *testing.T) {
	store := NewAssetStore(testAssetBaseURL, time.Hour)
	pngBytes := []byte{0x89, 0x50, 0x4E, 0x47}

	first, err := store.Issue(pngBytes, "image/png", ".png", "")
	if err != nil {
		t.Fatalf("first Issue() unexpected error = %v", err)
	}
	second, err := store.Issue(pngBytes, "image/png", ".png", "")
	if err != nil {
		t.Fatalf("second Issue() unexpected error = %v", err)
	}

	if first.URL == second.URL {
		t.Errorf("Issue() returned the same URL %q twice, want distinct URLs", first.URL)
	}
}

func TestAssetStore_Lookup(t *testing.T) {
	pngBytes := []byte{0x89, 0x50, 0x4E, 0x47}

	type lookupResult struct {
		Data        []byte
		ContentType string
		Err         error
	}
	type lookupOutcome struct {
		First  lookupResult
		Second lookupResult
	}

	testCases := []struct {
		name        string
		ttl         time.Duration
		contentType string
		extension   string
		fileName    func(grant AssetGrant) string
		want        lookupOutcome
	}{
		{
			name:        "issued PNG URL can be read repeatedly before expiry",
			ttl:         time.Hour,
			contentType: "image/png",
			extension:   ".png",
			fileName: func(grant AssetGrant) string {
				return strings.TrimPrefix(grant.URL, testAssetBaseURL)
			},
			want: lookupOutcome{
				First:  lookupResult{Data: pngBytes, ContentType: "image/png"},
				Second: lookupResult{Data: pngBytes, ContentType: "image/png"},
			},
		},
		{
			name:        "extension without leading dot is normalized",
			ttl:         time.Hour,
			contentType: "image/svg+xml",
			extension:   "svg",
			fileName: func(grant AssetGrant) string {
				return strings.TrimPrefix(grant.URL, testAssetBaseURL)
			},
			want: lookupOutcome{
				First:  lookupResult{Data: pngBytes, ContentType: "image/svg+xml"},
				Second: lookupResult{Data: pngBytes, ContentType: "image/svg+xml"},
			},
		},
		{
			name:        "extensionless asset can be read when issued without extension",
			ttl:         time.Hour,
			contentType: "application/octet-stream",
			extension:   "",
			fileName: func(grant AssetGrant) string {
				return strings.TrimPrefix(grant.URL, testAssetBaseURL)
			},
			want: lookupOutcome{
				First:  lookupResult{Data: pngBytes, ContentType: "application/octet-stream"},
				Second: lookupResult{Data: pngBytes, ContentType: "application/octet-stream"},
			},
		},
		{
			name:        "file name never issued is unknown",
			ttl:         time.Hour,
			contentType: "image/png",
			extension:   ".png",
			fileName: func(grant AssetGrant) string {
				return "not-issued.png"
			},
			want: lookupOutcome{
				First:  lookupResult{Err: ErrUnknownAsset},
				Second: lookupResult{Err: ErrUnknownAsset},
			},
		},
		{
			name:        "token requested without its issued extension is unknown",
			ttl:         time.Hour,
			contentType: "image/png",
			extension:   ".png",
			fileName: func(grant AssetGrant) string {
				return strings.TrimSuffix(strings.TrimPrefix(grant.URL, testAssetBaseURL), ".png")
			},
			want: lookupOutcome{
				First:  lookupResult{Err: ErrUnknownAsset},
				Second: lookupResult{Err: ErrUnknownAsset},
			},
		},
		{
			name:        "token requested with mismatched extension is unknown",
			ttl:         time.Hour,
			contentType: "image/png",
			extension:   ".png",
			fileName: func(grant AssetGrant) string {
				return strings.TrimSuffix(strings.TrimPrefix(grant.URL, testAssetBaseURL), ".png") + ".svg"
			},
			want: lookupOutcome{
				First:  lookupResult{Err: ErrUnknownAsset},
				Second: lookupResult{Err: ErrUnknownAsset},
			},
		},
		{
			name:        "bare extension without token is unknown",
			ttl:         time.Hour,
			contentType: "image/png",
			extension:   ".png",
			fileName: func(grant AssetGrant) string {
				return ".png"
			},
			want: lookupOutcome{
				First:  lookupResult{Err: ErrUnknownAsset},
				Second: lookupResult{Err: ErrUnknownAsset},
			},
		},
		{
			name:        "expired asset URL returns ErrExpiredAsset then ErrUnknownAsset",
			ttl:         0,
			contentType: "image/png",
			extension:   ".png",
			fileName: func(grant AssetGrant) string {
				return strings.TrimPrefix(grant.URL, testAssetBaseURL)
			},
			want: lookupOutcome{
				First:  lookupResult{Err: ErrExpiredAsset},
				Second: lookupResult{Err: ErrUnknownAsset},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			store := NewAssetStore(testAssetBaseURL, tc.ttl)
			grant, err := store.Issue(pngBytes, tc.contentType, tc.extension, "")
			if err != nil {
				t.Fatalf("Issue() unexpected error = %v", err)
			}
			targetFile := tc.fileName(grant)

			firstEntry, firstErr := store.lookup(targetFile)
			secondEntry, secondErr := store.lookup(targetFile)

			got := lookupOutcome{
				First: lookupResult{
					Data:        firstEntry.data,
					ContentType: firstEntry.contentType,
					Err:         firstErr,
				},
				Second: lookupResult{
					Data:        secondEntry.data,
					ContentType: secondEntry.contentType,
					Err:         secondErr,
				},
			}
			if diff := cmp.Diff(tc.want, got, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("lookup() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestAssetStore_IssueSweepsExpiredTokens(t *testing.T) {
	pngBytes := []byte{0x89, 0x50, 0x4E, 0x47}

	type sweepOutcome struct {
		StoredTokenCount int
		FirstLookupErr   error
	}

	testCases := []struct {
		name string
		ttl  time.Duration
		want sweepOutcome
	}{
		{
			name: "sweeps expired asset tokens on subsequent issue",
			ttl:  0,
			want: sweepOutcome{
				StoredTokenCount: 1,
				FirstLookupErr:   ErrUnknownAsset,
			},
		},
		{
			name: "keeps unexpired asset tokens on subsequent issue",
			ttl:  time.Hour,
			want: sweepOutcome{
				StoredTokenCount: 2,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			store := NewAssetStore(testAssetBaseURL, tc.ttl)
			firstGrant, err := store.Issue(pngBytes, "image/png", ".png", "")
			if err != nil {
				t.Fatalf("first Issue() unexpected error = %v", err)
			}
			firstFileName := strings.TrimPrefix(firstGrant.URL, testAssetBaseURL)
			if _, err := store.Issue(pngBytes, "image/png", ".png", ""); err != nil {
				t.Fatalf("second Issue() unexpected error = %v", err)
			}

			_, lookupErr := store.lookup(firstFileName)
			got := sweepOutcome{
				StoredTokenCount: len(store.entriesByToken),
				FirstLookupErr:   lookupErr,
			}
			if diff := cmp.Diff(tc.want, got, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("Issue() sweep mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestAssetStore_ServeAsset(t *testing.T) {
	pngBytes := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
	svgBytes := []byte("<svg xmlns=\"http://www.w3.org/2000/svg\"></svg>")

	type serveOutcome struct {
		StatusCode    int
		ContentType   string
		ContentLength string
		Body          []byte
	}

	testCases := []struct {
		name        string
		ttl         time.Duration
		payload     []byte
		contentType string
		extension   string
		method      string
		fileName    func(grant AssetGrant) string
		want        serveOutcome
	}{
		{
			name:        "GET returns PNG payload with image/png headers",
			ttl:         time.Hour,
			payload:     pngBytes,
			contentType: "image/png",
			extension:   ".png",
			method:      http.MethodGet,
			fileName: func(grant AssetGrant) string {
				return strings.TrimPrefix(grant.URL, testAssetBaseURL)
			},
			want: serveOutcome{
				StatusCode:    http.StatusOK,
				ContentType:   "image/png",
				ContentLength: "8",
				Body:          pngBytes,
			},
		},
		{
			name:        "GET returns SVG payload with image/svg+xml headers",
			ttl:         time.Hour,
			payload:     svgBytes,
			contentType: "image/svg+xml",
			extension:   ".svg",
			method:      http.MethodGet,
			fileName: func(grant AssetGrant) string {
				return strings.TrimPrefix(grant.URL, testAssetBaseURL)
			},
			want: serveOutcome{
				StatusCode:    http.StatusOK,
				ContentType:   "image/svg+xml",
				ContentLength: "46",
				Body:          svgBytes,
			},
		},
		{
			name:        "HEAD returns asset headers with empty body",
			ttl:         time.Hour,
			payload:     pngBytes,
			contentType: "image/png",
			extension:   ".png",
			method:      http.MethodHead,
			fileName: func(grant AssetGrant) string {
				return strings.TrimPrefix(grant.URL, testAssetBaseURL)
			},
			want: serveOutcome{
				StatusCode:    http.StatusOK,
				ContentType:   "image/png",
				ContentLength: "8",
				Body:          []byte{},
			},
		},
		{
			name:        "GET unknown token returns 404 JSON error",
			ttl:         time.Hour,
			payload:     pngBytes,
			contentType: "image/png",
			extension:   ".png",
			method:      http.MethodGet,
			fileName: func(grant AssetGrant) string {
				return "missing.png"
			},
			want: serveOutcome{
				StatusCode:  http.StatusNotFound,
				ContentType: "application/json",
				Body:        []byte("{\"error\":\"unknown asset URL\"}\n"),
			},
		},
		{
			name:        "GET expired token returns 410 JSON error",
			ttl:         0,
			payload:     pngBytes,
			contentType: "image/png",
			extension:   ".png",
			method:      http.MethodGet,
			fileName: func(grant AssetGrant) string {
				return strings.TrimPrefix(grant.URL, testAssetBaseURL)
			},
			want: serveOutcome{
				StatusCode:  http.StatusGone,
				ContentType: "application/json",
				Body:        []byte("{\"error\":\"asset URL has expired\"}\n"),
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			store := NewAssetStore(testAssetBaseURL, tc.ttl)
			grant, err := store.Issue(tc.payload, tc.contentType, tc.extension, "")
			if err != nil {
				t.Fatalf("Issue() unexpected error = %v", err)
			}
			targetFile := tc.fileName(grant)

			req := httptest.NewRequest(tc.method, testAssetBaseURL+targetFile, nil)
			rec := httptest.NewRecorder()

			store.ServeAsset(rec, req, targetFile)

			got := serveOutcome{
				StatusCode:    rec.Code,
				ContentType:   rec.Header().Get("Content-Type"),
				ContentLength: rec.Header().Get("Content-Length"),
				Body:          rec.Body.Bytes(),
			}
			if got.Body == nil {
				got.Body = []byte{}
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("ServeAsset() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestAssetStore_IssueStream verifies URL issuance, nil-source panic, distinct tokens, and expired token sweeping for stream-backed assets.
func TestAssetStore_IssueStream(t *testing.T) {
	// Panics when IssueStream receives a nil StreamableAsset.
	t.Run("panics on nil source", func(t *testing.T) {
		store := NewAssetStore(testAssetBaseURL, time.Hour)
		didPanic := false

		func() {
			defer func() {
				if r := recover(); r != nil {
					didPanic = true
				}
			}()
			store.IssueStream(nil, "application/octet-stream", ".khi", "test.khi")
		}()

		if !didPanic {
			t.Errorf("IssueStream(nil) did not panic, want panic")
		}
	})

	// Issues distinct <token>.khi URLs with normalized extension and future expiration.
	t.Run("issues distinct URLs with normalized extension", func(t *testing.T) {
		store := NewAssetStore(testAssetBaseURL, time.Hour)
		src := &memoryStreamableAsset{data: []byte("khi-archive-bytes")}
		before := time.Now()

		first := store.IssueStream(src, "application/octet-stream", "khi", "cluster.khi")
		second := store.IssueStream(src, "application/octet-stream", ".khi", "cluster.khi")

		if first.URL == second.URL {
			t.Errorf("IssueStream() returned the same URL %q twice, want distinct URLs", first.URL)
		}
		fileName, found := strings.CutPrefix(first.URL, testAssetBaseURL)
		if !found {
			t.Fatalf("IssueStream().URL = %q, want prefix %q", first.URL, testAssetBaseURL)
		}
		token, hasExt := strings.CutSuffix(fileName, ".khi")
		if !hasExt || token == "" {
			t.Fatalf("IssueStream() file name = %q, want non-empty <token>.khi", fileName)
		}
		if first.ExpiresAt.Before(before.Add(time.Hour)) {
			t.Errorf("IssueStream().ExpiresAt = %v, want at least %v", first.ExpiresAt, before.Add(time.Hour))
		}
		extensionless := store.IssueStream(src, "application/octet-stream", "", "cluster.khi")
		if strings.HasSuffix(extensionless.URL, ".") {
			t.Errorf("IssueStream() extensionless URL = %q, want no trailing dot", extensionless.URL)
		}
	})

	// Sweeps expired stream tokens when another asset is issued.
	t.Run("sweeps expired stream tokens on subsequent issue", func(t *testing.T) {
		store := NewAssetStore(testAssetBaseURL, 0)
		src := &memoryStreamableAsset{data: []byte("khi")}
		firstFile := strings.TrimPrefix(store.IssueStream(src, "application/octet-stream", ".khi", "a.khi").URL, testAssetBaseURL)

		store.IssueStream(src, "application/octet-stream", ".khi", "b.khi")

		_, err := store.lookup(firstFile)
		if !errors.Is(err, ErrUnknownAsset) {
			t.Errorf("lookup(firstFile) err = %v, want %v", err, ErrUnknownAsset)
		}
		if got := len(store.entriesByToken); got != 1 {
			t.Errorf("len(entriesByToken) = %d, want 1", got)
		}
	})
}

// TestAssetStore_ServeStreamAsset verifies GET, HEAD, Range, Content-Disposition, repeated downloads, and error handling for stream-backed assets.
func TestAssetStore_ServeStreamAsset(t *testing.T) {
	payload := []byte("0123456789abcdef")
	negativeSize := int64(-1)

	type serveStreamOutcome struct {
		StatusCode         int
		ContentType        string
		ContentLength      string
		ContentDisposition string
		ContentRange       string
		AcceptRanges       string
		ContentTypeOptions string
		Body               []byte
		OpenCount          int
		CloseCount         int
	}

	testCases := []struct {
		name             string
		ttl              time.Duration
		source           func() *memoryStreamableAsset
		downloadFileName string
		method           string
		rangeHeader      string
		fileName         func(grant AssetGrant) string
		want             serveStreamOutcome
	}{
		// Streams the full payload on GET with Content-Disposition, Accept-Ranges, and nosniff headers, opening and closing the reader once.
		{
			name: "GET returns full stream payload and headers",
			ttl:  time.Hour,
			source: func() *memoryStreamableAsset {
				return &memoryStreamableAsset{data: payload}
			},
			downloadFileName: "prod-cluster-1.khi",
			method:           http.MethodGet,
			fileName: func(grant AssetGrant) string {
				return strings.TrimPrefix(grant.URL, testAssetBaseURL)
			},
			want: serveStreamOutcome{
				StatusCode:         http.StatusOK,
				ContentType:        "application/octet-stream",
				ContentLength:      "16",
				ContentDisposition: "attachment; filename=prod-cluster-1.khi",
				AcceptRanges:       "bytes",
				ContentTypeOptions: "nosniff",
				Body:               payload,
				OpenCount:          1,
				CloseCount:         1,
			},
		},
		// Returns metadata headers on HEAD without opening a stream reader.
		{
			name: "HEAD returns headers with empty body and zero opens",
			ttl:  time.Hour,
			source: func() *memoryStreamableAsset {
				return &memoryStreamableAsset{data: payload}
			},
			downloadFileName: "prod-cluster-1.khi",
			method:           http.MethodHead,
			fileName: func(grant AssetGrant) string {
				return strings.TrimPrefix(grant.URL, testAssetBaseURL)
			},
			want: serveStreamOutcome{
				StatusCode:         http.StatusOK,
				ContentType:        "application/octet-stream",
				ContentLength:      "16",
				ContentDisposition: "attachment; filename=prod-cluster-1.khi",
				AcceptRanges:       "bytes",
				ContentTypeOptions: "nosniff",
				Body:               []byte{},
				OpenCount:          0,
				CloseCount:         0,
			},
		},
		// Serves a byte range slice with 206 Partial Content and Content-Range header.
		{
			name: "GET with valid Range returns 206 Partial Content",
			ttl:  time.Hour,
			source: func() *memoryStreamableAsset {
				return &memoryStreamableAsset{data: payload}
			},
			downloadFileName: "prod-cluster-1.khi",
			method:           http.MethodGet,
			rangeHeader:      "bytes=4-9",
			fileName: func(grant AssetGrant) string {
				return strings.TrimPrefix(grant.URL, testAssetBaseURL)
			},
			want: serveStreamOutcome{
				StatusCode:         http.StatusPartialContent,
				ContentType:        "application/octet-stream",
				ContentLength:      "6",
				ContentDisposition: "attachment; filename=prod-cluster-1.khi",
				ContentRange:       "bytes 4-9/16",
				AcceptRanges:       "bytes",
				ContentTypeOptions: "nosniff",
				Body:               []byte("456789"),
				OpenCount:          1,
				CloseCount:         1,
			},
		},
		// Rejects out-of-bounds byte ranges with 416 Range Not Satisfiable without opening a reader.
		{
			name: "GET with unsatisfiable Range returns 416",
			ttl:  time.Hour,
			source: func() *memoryStreamableAsset {
				return &memoryStreamableAsset{data: payload}
			},
			downloadFileName: "prod-cluster-1.khi",
			method:           http.MethodGet,
			rangeHeader:      "bytes=100-200",
			fileName: func(grant AssetGrant) string {
				return strings.TrimPrefix(grant.URL, testAssetBaseURL)
			},
			want: serveStreamOutcome{
				StatusCode:         http.StatusRequestedRangeNotSatisfiable,
				ContentType:        "text/plain; charset=utf-8",
				ContentDisposition: "attachment; filename=prod-cluster-1.khi",
				ContentRange:       "bytes */16",
				ContentTypeOptions: "nosniff",
				Body:               []byte("invalid range: failed to overlap\n"),
				OpenCount:          0,
				CloseCount:         0,
			},
		},
		// Serves a zero-byte streamable asset cleanly with 200 OK and zero reader opens.
		{
			name: "GET zero-byte stream returns 200 with Content-Length 0",
			ttl:  time.Hour,
			source: func() *memoryStreamableAsset {
				return &memoryStreamableAsset{data: []byte{}}
			},
			downloadFileName: "empty.khi",
			method:           http.MethodGet,
			fileName: func(grant AssetGrant) string {
				return strings.TrimPrefix(grant.URL, testAssetBaseURL)
			},
			want: serveStreamOutcome{
				StatusCode:         http.StatusOK,
				ContentType:        "application/octet-stream",
				ContentLength:      "0",
				ContentDisposition: "attachment; filename=empty.khi",
				AcceptRanges:       "bytes",
				ContentTypeOptions: "nosniff",
				Body:               []byte{},
				OpenCount:          0,
				CloseCount:         0,
			},
		},
		// Returns 404 JSON error without leaking file paths when the backing file disappears.
		{
			name: "GET missing backing file returns 404 JSON error",
			ttl:  time.Hour,
			source: func() *memoryStreamableAsset {
				return &memoryStreamableAsset{sizeErr: os.ErrNotExist}
			},
			downloadFileName: "missing.khi",
			method:           http.MethodGet,
			fileName: func(grant AssetGrant) string {
				return strings.TrimPrefix(grant.URL, testAssetBaseURL)
			},
			want: serveStreamOutcome{
				StatusCode:  http.StatusNotFound,
				ContentType: "application/json",
				Body:        []byte("{\"error\":\"asset file not found\"}\n"),
			},
		},
		// Returns 500 JSON error when Size fails with a non-NotExist I/O error.
		{
			name: "GET Size I/O error returns 500 JSON error",
			ttl:  time.Hour,
			source: func() *memoryStreamableAsset {
				return &memoryStreamableAsset{sizeErr: errors.New("disk failure")}
			},
			downloadFileName: "broken.khi",
			method:           http.MethodGet,
			fileName: func(grant AssetGrant) string {
				return strings.TrimPrefix(grant.URL, testAssetBaseURL)
			},
			want: serveStreamOutcome{
				StatusCode:  http.StatusInternalServerError,
				ContentType: "application/json",
				Body:        []byte("{\"error\":\"failed to read asset\"}\n"),
			},
		},
		// Returns 500 JSON error when Size reports a negative byte count.
		{
			name: "GET negative size returns 500 JSON error",
			ttl:  time.Hour,
			source: func() *memoryStreamableAsset {
				return &memoryStreamableAsset{sizeOverride: &negativeSize}
			},
			downloadFileName: "negative.khi",
			method:           http.MethodGet,
			fileName: func(grant AssetGrant) string {
				return strings.TrimPrefix(grant.URL, testAssetBaseURL)
			},
			want: serveStreamOutcome{
				StatusCode:  http.StatusInternalServerError,
				ContentType: "application/json",
				Body:        []byte("{\"error\":\"failed to read asset\"}\n"),
			},
		},
		// Returns 500 JSON error before committing 200 OK when OpenRange fails on non-Range GET.
		{
			name: "GET OpenRange error returns 500 JSON error before headers",
			ttl:  time.Hour,
			source: func() *memoryStreamableAsset {
				return &memoryStreamableAsset{
					data:    payload,
					openErr: errors.New("permission denied"),
				}
			},
			downloadFileName: "unreadable.khi",
			method:           http.MethodGet,
			fileName: func(grant AssetGrant) string {
				return strings.TrimPrefix(grant.URL, testAssetBaseURL)
			},
			want: serveStreamOutcome{
				StatusCode:  http.StatusInternalServerError,
				ContentType: "application/json",
				Body:        []byte("{\"error\":\"failed to read asset\"}\n"),
				OpenCount:   1,
			},
		},
		// Returns 410 JSON error when the stream URL has expired.
		{
			name: "GET expired stream token returns 410 JSON error",
			ttl:  0,
			source: func() *memoryStreamableAsset {
				return &memoryStreamableAsset{data: payload}
			},
			downloadFileName: "expired.khi",
			method:           http.MethodGet,
			fileName: func(grant AssetGrant) string {
				return strings.TrimPrefix(grant.URL, testAssetBaseURL)
			},
			want: serveStreamOutcome{
				StatusCode:  http.StatusGone,
				ContentType: "application/json",
				Body:        []byte("{\"error\":\"asset URL has expired\"}\n"),
			},
		},
		// Returns 404 JSON error when requested with a mismatched extension.
		{
			name: "GET stream token with wrong extension returns 404 JSON error",
			ttl:  time.Hour,
			source: func() *memoryStreamableAsset {
				return &memoryStreamableAsset{data: payload}
			},
			downloadFileName: "prod.khi",
			method:           http.MethodGet,
			fileName: func(grant AssetGrant) string {
				return strings.TrimSuffix(strings.TrimPrefix(grant.URL, testAssetBaseURL), ".khi") + ".png"
			},
			want: serveStreamOutcome{
				StatusCode:  http.StatusNotFound,
				ContentType: "application/json",
				Body:        []byte("{\"error\":\"unknown asset URL\"}\n"),
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			src := tc.source()
			store := NewAssetStore(testAssetBaseURL, tc.ttl)
			grant := store.IssueStream(src, "application/octet-stream", ".khi", tc.downloadFileName)
			targetFile := tc.fileName(grant)
			req := httptest.NewRequest(tc.method, testAssetBaseURL+targetFile, nil)
			if tc.rangeHeader != "" {
				req.Header.Set("Range", tc.rangeHeader)
			}
			rec := httptest.NewRecorder()

			store.ServeAsset(rec, req, targetFile)

			openCount, closeCount := src.counts()
			body := rec.Body.Bytes()
			if body == nil {
				body = []byte{}
			}
			got := serveStreamOutcome{
				StatusCode:         rec.Code,
				ContentType:        rec.Header().Get("Content-Type"),
				ContentLength:      rec.Header().Get("Content-Length"),
				ContentDisposition: rec.Header().Get("Content-Disposition"),
				ContentRange:       rec.Header().Get("Content-Range"),
				AcceptRanges:       rec.Header().Get("Accept-Ranges"),
				ContentTypeOptions: rec.Header().Get("X-Content-Type-Options"),
				Body:               body,
				OpenCount:          openCount,
				CloseCount:         closeCount,
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("ServeAsset() stream mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestAssetStore_ServeStreamAssetRepeatedDownloads verifies that an unexpired stream URL serves identical bytes across multiple GET requests.
func TestAssetStore_ServeStreamAssetRepeatedDownloads(t *testing.T) {
	payload := []byte("repeated-khi-archive-payload")
	src := &memoryStreamableAsset{data: payload}
	store := NewAssetStore(testAssetBaseURL, time.Hour)
	grant := store.IssueStream(src, "application/octet-stream", ".khi", "repeat.khi")
	targetFile := strings.TrimPrefix(grant.URL, testAssetBaseURL)

	var gotBodies [][]byte
	for range 2 {
		req := httptest.NewRequest(http.MethodGet, grant.URL, nil)
		rec := httptest.NewRecorder()
		store.ServeAsset(rec, req, targetFile)
		if rec.Code != http.StatusOK {
			t.Fatalf("ServeAsset() status = %d, want %d", rec.Code, http.StatusOK)
		}
		gotBodies = append(gotBodies, append([]byte(nil), rec.Body.Bytes()...))
	}

	wantBodies := [][]byte{payload, payload}
	if diff := cmp.Diff(wantBodies, gotBodies); diff != "" {
		t.Errorf("repeated GET bodies mismatch (-want +got):\n%s", diff)
	}
	openCount, closeCount := src.counts()
	if openCount != 2 || closeCount != 2 {
		t.Errorf("openCount=%d closeCount=%d, want 2 and 2", openCount, closeCount)
	}
}

// TestAssetStore_ServeStreamContentDisposition verifies Content-Disposition encoding for plain, spaced, and Unicode download filenames.
func TestAssetStore_ServeStreamContentDisposition(t *testing.T) {
	store := NewAssetStore(testAssetBaseURL, time.Hour)
	src := &memoryStreamableAsset{data: []byte("khi")}
	inputs := []string{
		"prod-cluster-1.khi",
		"Google Kubernetes Engine.khi",
		"障害調査.khi",
	}

	got := make([]string, 0, len(inputs))
	for _, name := range inputs {
		grant := store.IssueStream(src, "application/octet-stream", ".khi", name)
		targetFile := strings.TrimPrefix(grant.URL, testAssetBaseURL)
		req := httptest.NewRequest(http.MethodHead, grant.URL, nil)
		rec := httptest.NewRecorder()
		store.ServeAsset(rec, req, targetFile)
		got = append(got, rec.Header().Get("Content-Disposition"))
	}

	want := []string{
		"attachment; filename=prod-cluster-1.khi",
		`attachment; filename="Google Kubernetes Engine.khi"`,
		"attachment; filename*=utf-8''%E9%9A%9C%E5%AE%B3%E8%AA%BF%E6%9F%BB.khi",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Content-Disposition mismatch (-want +got):\n%s", diff)
	}
}

// TestStreamReadSeeker_SequentialReadAndClose verifies multi-chunk reads from an offset without reopening, EOF without opening at size, and idempotent Close.
func TestStreamReadSeeker_SequentialReadAndClose(t *testing.T) {
	src := &memoryStreamableAsset{data: []byte("0123456789abcdef")}
	rs := newStreamReadSeeker(src, 16)

	pos, err := rs.Seek(-6, io.SeekEnd)
	if err != nil {
		t.Fatalf("Seek(-6, SeekEnd) unexpected error: %v", err)
	}
	if pos != 10 {
		t.Fatalf("Seek(-6, SeekEnd) = %d, want 10", pos)
	}
	// Read with a 2-byte buffer via io.ReadAll wrapper to force multiple Read calls on one opened reader.
	out, err := readAllWithChunkSize(rs, 2)
	if err != nil {
		t.Fatalf("readAllWithChunkSize() unexpected error: %v", err)
	}
	if err := rs.Close(); err != nil {
		t.Fatalf("first Close() unexpected error: %v", err)
	}
	if err := rs.Close(); err != nil {
		t.Fatalf("second Close() unexpected error: %v", err)
	}

	if diff := cmp.Diff([]byte("abcdef"), out); diff != "" {
		t.Errorf("Read() payload mismatch (-want +got):\n%s", diff)
	}
	openCount, closeCount := src.counts()
	if openCount != 1 {
		t.Errorf("openCount = %d, want 1", openCount)
	}
	if closeCount != 1 {
		t.Errorf("closeCount = %d, want 1", closeCount)
	}
	wantRanges := [][2]int64{{10, 6}}
	if diff := cmp.Diff(wantRanges, src.recordedRanges()); diff != "" {
		t.Errorf("OpenRange calls mismatch (-want +got):\n%s", diff)
	}
}

// TestStreamReadSeeker_ReadAtEOFSkipsOpen verifies that reading when offset equals size returns io.EOF without opening the backing store.
func TestStreamReadSeeker_ReadAtEOFSkipsOpen(t *testing.T) {
	src := &memoryStreamableAsset{data: []byte("0123456789")}
	rs := newStreamReadSeeker(src, 10)
	defer rs.Close()

	if _, err := rs.Seek(0, io.SeekEnd); err != nil {
		t.Fatalf("Seek(0, SeekEnd) unexpected error: %v", err)
	}
	n, err := rs.Read(make([]byte, 4))

	if n != 0 {
		t.Errorf("Read() at EOF n = %d, want 0", n)
	}
	if !errors.Is(err, io.EOF) {
		t.Errorf("Read() at EOF err = %v, want %v", err, io.EOF)
	}
	openCount, _ := src.counts()
	if openCount != 0 {
		t.Errorf("openCount = %d, want 0", openCount)
	}
}

// TestStreamReadSeeker_Seek verifies SeekStart, SeekCurrent, SeekEnd, negative position rejection, and invalid whence rejection.
func TestStreamReadSeeker_Seek(t *testing.T) {
	src := &memoryStreamableAsset{data: []byte("0123456789")}
	rs := newStreamReadSeeker(src, 10)
	defer rs.Close()

	testCases := []struct {
		name    string
		offset  int64
		whence  int
		wantPos int64
		wantErr bool
	}{
		// Seeks relative to the start of the stream.
		{
			name:    "SeekStart to 4",
			offset:  4,
			whence:  io.SeekStart,
			wantPos: 4,
		},
		// Seeks forward relative to the current stream position.
		{
			name:    "SeekCurrent by +3",
			offset:  3,
			whence:  io.SeekCurrent,
			wantPos: 7,
		},
		// Seeks backward relative to the end of the stream.
		{
			name:    "SeekEnd by -2",
			offset:  -2,
			whence:  io.SeekEnd,
			wantPos: 8,
		},
		// Rejects a seek that would land before byte 0.
		{
			name:    "negative position rejected",
			offset:  -1,
			whence:  io.SeekStart,
			wantErr: true,
		},
		// Rejects an unrecognized whence constant.
		{
			name:    "invalid whence rejected",
			offset:  0,
			whence:  99,
			wantErr: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			gotPos, err := rs.Seek(tc.offset, tc.whence)

			if (err != nil) != tc.wantErr {
				t.Fatalf("Seek(%d, %d) err = %v, wantErr %v", tc.offset, tc.whence, err, tc.wantErr)
			}
			if !tc.wantErr && gotPos != tc.wantPos {
				t.Errorf("Seek(%d, %d) = %d, want %d", tc.offset, tc.whence, gotPos, tc.wantPos)
			}
		})
	}
}

// TestAssetStore_ServeSecurityHeadersAndDisposition verifies security response headers and optional attachment Content-Disposition across buffered and stream assets.
func TestAssetStore_ServeSecurityHeadersAndDisposition(t *testing.T) {
	type headerOutcome struct {
		StatusCode         int
		ContentType        string
		ContentTypeOptions string
		CacheControl       string
		CSP                string
		ContentDisposition string
	}

	testCases := []struct {
		name             string
		stream           bool
		contentType      string
		extension        string
		downloadFileName string
		want             headerOutcome
	}{
		// Serves buffered markdown assets with attachment disposition and sandboxing headers.
		{
			name:             "buffered markdown with download filename",
			contentType:      "text/markdown; charset=utf-8",
			extension:        ".md",
			downloadFileName: "report.md",
			want: headerOutcome{
				StatusCode:         http.StatusOK,
				ContentType:        "text/markdown; charset=utf-8",
				ContentTypeOptions: "nosniff",
				CacheControl:       "no-store",
				CSP:                "sandbox",
				ContentDisposition: `attachment; filename=report.md`,
			},
		},
		// Keeps buffered PNG assets inline while still setting security headers.
		{
			name:        "buffered PNG without download filename",
			contentType: "image/png",
			extension:   ".png",
			want: headerOutcome{
				StatusCode:         http.StatusOK,
				ContentType:        "image/png",
				ContentTypeOptions: "nosniff",
				CacheControl:       "no-store",
				CSP:                "sandbox",
				ContentDisposition: "",
			},
		},
		// Serves streamed assets with identical security headers and attachment disposition.
		{
			name:             "stream asset with download filename",
			stream:           true,
			contentType:      "application/octet-stream",
			extension:        ".khi",
			downloadFileName: "cluster.khi",
			want: headerOutcome{
				StatusCode:         http.StatusOK,
				ContentType:        "application/octet-stream",
				ContentTypeOptions: "nosniff",
				CacheControl:       "no-store",
				CSP:                "sandbox",
				ContentDisposition: `attachment; filename=cluster.khi`,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			store := NewAssetStore(testAssetBaseURL, time.Hour)
			payload := []byte("# Report\n")
			var grant AssetGrant
			if tc.stream {
				grant = store.IssueStream(&memoryStreamableAsset{
					data: payload,
				}, tc.contentType, tc.extension, tc.downloadFileName)
			} else {
				var err error
				grant, err = store.Issue(payload, tc.contentType, tc.extension, tc.downloadFileName)
				if err != nil {
					t.Fatalf("Issue() unexpected error = %v", err)
				}
			}
			fileName := strings.TrimPrefix(grant.URL, testAssetBaseURL)
			req := httptest.NewRequest(http.MethodGet, grant.URL, nil)
			rec := httptest.NewRecorder()

			store.ServeAsset(rec, req, fileName)

			got := headerOutcome{
				StatusCode:         rec.Code,
				ContentType:        rec.Header().Get("Content-Type"),
				ContentTypeOptions: rec.Header().Get("X-Content-Type-Options"),
				CacheControl:       rec.Header().Get("Cache-Control"),
				CSP:                rec.Header().Get("Content-Security-Policy"),
				ContentDisposition: rec.Header().Get("Content-Disposition"),
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("ServeAsset() headers mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestAssetStore_IssueByteLimit verifies Issue enforces maxTotalBytes by rejecting oversized payloads without eviction while evicting existing entries for an exact-limit payload.
func TestAssetStore_IssueByteLimit(t *testing.T) {
	testCases := []struct {
		name            string
		payload         string
		wantErr         error
		wantExistingErr error
	}{
		// Rejects a payload exceeding maxTotalBytes without evicting an existing entry.
		{
			name:            "rejects oversized payload without evicting existing",
			payload:         "123456789",
			wantErr:         ErrAssetTooLarge,
			wantExistingErr: nil,
		},
		// Accepts a payload equal to maxTotalBytes and evicts the existing entry to fit.
		{
			name:            "accepts exact byte limit and evicts existing",
			payload:         "12345678",
			wantErr:         nil,
			wantExistingErr: ErrUnknownAsset,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			store := NewAssetStore(testAssetBaseURL, time.Hour)
			store.maxTotalBytes = 8
			existing, err := store.Issue([]byte("1234"), "text/plain", ".txt", "")
			if err != nil {
				t.Fatalf("existing Issue() unexpected error = %v", err)
			}
			existingFile := strings.TrimPrefix(existing.URL, testAssetBaseURL)

			_, gotErr := store.Issue([]byte(tc.payload), "text/plain", ".txt", "")

			if !errors.Is(gotErr, tc.wantErr) {
				t.Errorf("Issue() err = %v, want %v", gotErr, tc.wantErr)
			}
			_, gotExistingErr := store.lookup(existingFile)
			if !errors.Is(gotExistingErr, tc.wantExistingErr) {
				t.Errorf("existing lookup() err = %v, want %v", gotExistingErr, tc.wantExistingErr)
			}
		})
	}
}

// TestAssetStore_LRUEvictionByEntryCount verifies lookup refreshes recency so entry-count eviction removes the least-recently-used entry.
func TestAssetStore_LRUEvictionByEntryCount(t *testing.T) {
	store := NewAssetStore(testAssetBaseURL, time.Hour)
	store.maxEntries = 2
	first, err := store.Issue([]byte("a"), "text/plain", ".txt", "")
	if err != nil {
		t.Fatalf("first Issue() unexpected error = %v", err)
	}
	second, err := store.Issue([]byte("b"), "text/plain", ".txt", "")
	if err != nil {
		t.Fatalf("second Issue() unexpected error = %v", err)
	}
	firstFile := strings.TrimPrefix(first.URL, testAssetBaseURL)
	secondFile := strings.TrimPrefix(second.URL, testAssetBaseURL)
	if _, err := store.lookup(firstFile); err != nil {
		t.Fatalf("refresh lookup() unexpected error = %v", err)
	}

	third, err := store.Issue([]byte("c"), "text/plain", ".txt", "")
	if err != nil {
		t.Fatalf("third Issue() unexpected error = %v", err)
	}
	thirdFile := strings.TrimPrefix(third.URL, testAssetBaseURL)
	_, secondAfterThird := store.lookup(secondFile)
	// Issue fourth without reading third first so Issue itself must advance third's sequence past refreshed first.
	fourth, err := store.Issue([]byte("d"), "text/plain", ".txt", "")
	if err != nil {
		t.Fatalf("fourth Issue() unexpected error = %v", err)
	}
	fourthFile := strings.TrimPrefix(fourth.URL, testAssetBaseURL)
	_, firstAfterFourth := store.lookup(firstFile)
	_, thirdAfterFourth := store.lookup(thirdFile)
	_, fourthAfterFourth := store.lookup(fourthFile)

	if !errors.Is(secondAfterThird, ErrUnknownAsset) {
		t.Errorf("second lookup after third issue = %v, want ErrUnknownAsset", secondAfterThird)
	}
	if !errors.Is(firstAfterFourth, ErrUnknownAsset) {
		t.Errorf("first lookup after fourth issue = %v, want ErrUnknownAsset", firstAfterFourth)
	}
	if thirdAfterFourth != nil {
		t.Errorf("third lookup after fourth issue = %v, want nil", thirdAfterFourth)
	}
	if fourthAfterFourth != nil {
		t.Errorf("fourth lookup after fourth issue = %v, want nil", fourthAfterFourth)
	}
}

// TestAssetStore_LRUEvictionByBytesSkipsStream verifies byte-budget eviction removes the oldest buffered entry rather than an older zero-byte stream entry.
func TestAssetStore_LRUEvictionByBytesSkipsStream(t *testing.T) {
	store := NewAssetStore(testAssetBaseURL, 10*time.Minute)
	store.maxTotalBytes = 10
	streamGrant := store.IssueStream(&memoryStreamableAsset{
		data: []byte("stream-not-counted"),
	}, "application/octet-stream", ".khi", "a.khi")
	streamFile := strings.TrimPrefix(streamGrant.URL, testAssetBaseURL)
	bufA, err := store.Issue([]byte("123456"), "text/plain", ".txt", "")
	if err != nil {
		t.Fatalf("bufA Issue() unexpected error = %v", err)
	}
	bufAFile := strings.TrimPrefix(bufA.URL, testAssetBaseURL)
	if _, err := store.Issue([]byte("1234"), "text/plain", ".txt", ""); err != nil {
		t.Fatalf("bufB Issue() unexpected error = %v", err)
	}

	// Adding 5 bytes exceeds 10 and must evict buffered bufA (6 bytes) rather than the older zero-byte stream entry.
	_, gotErr := store.Issue([]byte("12345"), "text/plain", ".txt", "")

	if gotErr != nil {
		t.Fatalf("bufC Issue() unexpected error = %v", gotErr)
	}
	if _, err := store.lookup(streamFile); err != nil {
		t.Errorf("stream lookup = %v, want nil (stream entry must not be evicted for bytes)", err)
	}
	if _, err := store.lookup(bufAFile); !errors.Is(err, ErrUnknownAsset) {
		t.Errorf("bufA lookup = %v, want ErrUnknownAsset", err)
	}
}

// TestAssetStore_ExpiredLookupReleasesTotalBytes verifies looking up an expired buffered entry returns ErrExpiredAsset and releases its bytes from totalBytes.
func TestAssetStore_ExpiredLookupReleasesTotalBytes(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	store := NewAssetStore(testAssetBaseURL, 10*time.Minute)
	store.now = func() time.Time {
		return now
	}
	bufA, err := store.Issue([]byte("1234"), "text/plain", ".txt", "")
	if err != nil {
		t.Fatalf("bufA Issue() unexpected error = %v", err)
	}
	bufAFile := strings.TrimPrefix(bufA.URL, testAssetBaseURL)
	now = now.Add(5 * time.Minute)
	if _, err := store.Issue([]byte("12345"), "text/plain", ".txt", ""); err != nil {
		t.Fatalf("bufB Issue() unexpected error = %v", err)
	}
	now = now.Add(6 * time.Minute)

	_, gotErr := store.lookup(bufAFile)

	if !errors.Is(gotErr, ErrExpiredAsset) {
		t.Errorf("bufA lookup after expiry = %v, want ErrExpiredAsset", gotErr)
	}
	if store.totalBytes != 5 {
		t.Errorf("totalBytes after bufA expiry = %d, want 5", store.totalBytes)
	}
}

func (a *memoryStreamableAsset) Size() (int64, error) {
	if a.sizeErr != nil {
		return 0, a.sizeErr
	}
	if a.sizeOverride != nil {
		return *a.sizeOverride, nil
	}
	return int64(len(a.data)), nil
}

func (a *memoryStreamableAsset) OpenRange(offset, length int64) (io.ReadCloser, error) {
	a.mu.Lock()
	a.openCount++
	a.openRanges = append(a.openRanges, [2]int64{offset, length})
	a.mu.Unlock()
	if a.openErr != nil {
		return nil, a.openErr
	}
	end := min(offset+length, int64(len(a.data)))
	slice := a.data[offset:end]
	return &trackedReadCloser{
		reader: bytes.NewReader(slice),
		onClose: func() {
			a.mu.Lock()
			a.closeCount++
			a.mu.Unlock()
		},
	}, nil
}

func (a *memoryStreamableAsset) counts() (int, int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.openCount, a.closeCount
}

func (a *memoryStreamableAsset) recordedRanges() [][2]int64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([][2]int64(nil), a.openRanges...)
}

func (r *trackedReadCloser) Read(p []byte) (int, error) {
	return r.reader.Read(p)
}

func (r *trackedReadCloser) Close() error {
	if r.onClose != nil {
		r.onClose()
	}
	return nil
}

func readAllWithChunkSize(r io.Reader, chunkSize int) ([]byte, error) {
	var out []byte
	buf := make([]byte, chunkSize)
	for {
		n, err := r.Read(buf)
		out = append(out, buf[:n]...)
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
	}
}
