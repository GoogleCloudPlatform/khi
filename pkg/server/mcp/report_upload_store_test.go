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
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

const (
	testReportUploadBaseURL = "http://127.0.0.1:8080/api/v1/mcp-report-uploads/"
	testMaxReportBytes      = 16
)

type reportUploadFuncReader struct {
	readFn func(p []byte) (int, error)
}

func (r reportUploadFuncReader) Read(p []byte) (int, error) {
	return r.readFn(p)
}

type failingReportResponseWriter struct {
	header http.Header
	status int
}

func (w *failingReportResponseWriter) Header() http.Header {
	if w.header == nil {
		w.header = make(http.Header)
	}
	return w.header
}

func (w *failingReportResponseWriter) WriteHeader(statusCode int) {
	w.status = statusCode
}

func (w *failingReportResponseWriter) Write([]byte) (int, error) {
	return 0, errors.New("broken pipe")
}

// TestReportUploadStore_Issue verifies grant issuance generates distinct IDs and URL tokens, sets metadata, and sweeps expired entries.
func TestReportUploadStore_Issue(t *testing.T) {
	// Issues distinct reportUploadId and uploadToken values with configured prefix, size limit, and expiration.
	t.Run("issues distinct upload IDs and URL tokens", func(t *testing.T) {
		now := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
		store := NewReportUploadStore(testReportUploadBaseURL, testMaxReportBytes, 30*time.Minute)
		store.now = func() time.Time { return now }

		first := store.Issue()
		second := store.Issue()

		firstToken, hasPrefix := strings.CutPrefix(first.URL, testReportUploadBaseURL)
		if !hasPrefix {
			t.Fatalf("first.URL = %q, want prefix %q", first.URL, testReportUploadBaseURL)
		}
		if firstToken == "" {
			t.Errorf("first upload token is empty")
		}
		if first.ReportUploadID == "" {
			t.Errorf("first.ReportUploadID is empty")
		}
		if first.ReportUploadID == firstToken {
			t.Errorf("first.ReportUploadID == uploadToken (%q), want separate tokens", first.ReportUploadID)
		}
		if first.ReportUploadID == second.ReportUploadID {
			t.Errorf("Issue() returned duplicate ReportUploadID %q", first.ReportUploadID)
		}
		if first.URL == second.URL {
			t.Errorf("Issue() returned duplicate URL %q", first.URL)
		}
		if first.MaxSizeBytes != testMaxReportBytes {
			t.Errorf("first.MaxSizeBytes = %d, want %d", first.MaxSizeBytes, testMaxReportBytes)
		}
		wantExpiry := now.Add(30 * time.Minute)
		if !first.ExpiresAt.Equal(wantExpiry) {
			t.Errorf("first.ExpiresAt = %v, want %v", first.ExpiresAt, wantExpiry)
		}
	})

	// Sweeps expired entries on subsequent Issue calls while keeping unexpired entries intact.
	t.Run("sweeps expired entries on subsequent issue", func(t *testing.T) {
		now := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
		store := NewReportUploadStore(testReportUploadBaseURL, testMaxReportBytes, 10*time.Minute)
		store.now = func() time.Time { return now }
		expiredGrant := store.Issue()

		now = now.Add(10 * time.Minute)
		activeGrant := store.Issue()

		_, expiredErr := store.Lookup(expiredGrant.ReportUploadID)
		if !errors.Is(expiredErr, ErrUnknownReportUpload) {
			t.Errorf("Lookup(expiredGrant) err = %v, want %v", expiredErr, ErrUnknownReportUpload)
		}
		_, activeErr := store.Lookup(activeGrant.ReportUploadID)
		if !errors.Is(activeErr, ErrPendingReportUpload) {
			t.Errorf("Lookup(activeGrant) err = %v, want %v", activeErr, ErrPendingReportUpload)
		}
		if got := len(store.entriesByID); got != 1 {
			t.Errorf("len(entriesByID) = %d, want 1", got)
		}
		if got := len(store.idByUploadToken); got != 1 {
			t.Errorf("len(idByUploadToken) = %d, want 1", got)
		}
	})
}

// TestReportUploadStore_Lookup verifies pending, uploaded, unknown, expired, repeated-read, and expired-sweep lookup contracts.
func TestReportUploadStore_Lookup(t *testing.T) {
	type lookupAttempt struct {
		Content string
		Err     error
	}
	type lookupOutcome struct {
		First      lookupAttempt
		Second     lookupAttempt
		EntryCount int
		TotalBytes int64
	}

	testCases := []struct {
		name           string
		uploadBody     string
		advance        time.Duration
		overrideLookup string
		addStaleEntry  bool
		want           lookupOutcome
	}{
		// Returns ErrPendingReportUpload when no body has been uploaded yet and keeps the grant pending.
		{
			name: "pending upload returns ErrPendingReportUpload",
			want: lookupOutcome{
				First:      lookupAttempt{Err: ErrPendingReportUpload},
				Second:     lookupAttempt{Err: ErrPendingReportUpload},
				EntryCount: 1,
				TotalBytes: 0,
			},
		},
		// Keeps an uploaded report readable across repeated Lookup calls before expiration.
		{
			name:       "uploaded report stays readable across repeated lookups",
			uploadBody: "# Incident\n",
			want: lookupOutcome{
				First:      lookupAttempt{Content: "# Incident\n"},
				Second:     lookupAttempt{Content: "# Incident\n"},
				EntryCount: 1,
				TotalBytes: 11,
			},
		},
		// Returns ErrUnknownReportUpload for an ID that was never issued and sweeps unrelated expired entries.
		{
			name:           "unknown ID returns ErrUnknownReportUpload and sweeps stale entries",
			overrideLookup: "never-issued",
			addStaleEntry:  true,
			advance:        15 * time.Minute,
			want: lookupOutcome{
				First:      lookupAttempt{Err: ErrUnknownReportUpload},
				Second:     lookupAttempt{Err: ErrUnknownReportUpload},
				EntryCount: 0,
				TotalBytes: 0,
			},
		},
		// Returns ErrExpiredReportUpload on first lookup of an expired pending grant, deletes it, then returns ErrUnknownReportUpload.
		{
			name:    "expired pending grant returns ErrExpiredReportUpload then ErrUnknownReportUpload",
			advance: 10 * time.Minute,
			want: lookupOutcome{
				First:      lookupAttempt{Err: ErrExpiredReportUpload},
				Second:     lookupAttempt{Err: ErrUnknownReportUpload},
				EntryCount: 0,
				TotalBytes: 0,
			},
		},
		// Returns ErrExpiredReportUpload on first lookup of an expired uploaded report, frees totalBytes, then returns ErrUnknownReportUpload.
		{
			name:       "expired uploaded report returns ErrExpiredReportUpload and frees bytes",
			uploadBody: "# Report",
			advance:    10 * time.Minute,
			want: lookupOutcome{
				First:      lookupAttempt{Err: ErrExpiredReportUpload},
				Second:     lookupAttempt{Err: ErrUnknownReportUpload},
				EntryCount: 0,
				TotalBytes: 0,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
			store := NewReportUploadStore(testReportUploadBaseURL, testMaxReportBytes, 10*time.Minute)
			store.now = func() time.Time { return now }

			grant := store.Issue()
			if tc.uploadBody != "" {
				token := strings.TrimPrefix(grant.URL, testReportUploadBaseURL)
				rec := httptest.NewRecorder()
				req := httptest.NewRequest(http.MethodPut, grant.URL, strings.NewReader(tc.uploadBody))
				store.ServeUpload(rec, req, token)
				if rec.Code != http.StatusOK {
					t.Fatalf("setup ServeUpload() status = %d, want 200: %s", rec.Code, rec.Body.String())
				}
			}
			if tc.addStaleEntry {
				store.Issue()
			}
			now = now.Add(tc.advance)

			lookupID := grant.ReportUploadID
			if tc.overrideLookup != "" {
				lookupID = tc.overrideLookup
			}

			firstContent, firstErr := store.Lookup(lookupID)
			secondContent, secondErr := store.Lookup(lookupID)

			got := lookupOutcome{
				First:      lookupAttempt{Content: firstContent, Err: firstErr},
				Second:     lookupAttempt{Content: secondContent, Err: secondErr},
				EntryCount: len(store.entriesByID),
				TotalBytes: store.totalBytes,
			}
			if diff := cmp.Diff(tc.want, got, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("Lookup() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestReportUploadStore_ServeUpload verifies HTTP PUT validation, status codes, security headers, and error responses.
func TestReportUploadStore_ServeUpload(t *testing.T) {
	type uploadOutcome struct {
		Status             int
		ContentType        string
		ContentTypeOptions string
		Body               string
		StoredContent      string
		LookupErr          error
	}

	testCases := []struct {
		name              string
		buildRequest      func(store *ReportUploadStore, grant ReportUploadGrant, clock *time.Time) (*http.Request, string)
		wantStatus        int
		wantSuccess       bool
		wantSizeBytes     int64
		wantErrorBody     string
		wantStoredContent string
		wantLookupErr     error
	}{
		// Stores a valid Markdown report whose size matches maxSizeBytes exactly and returns 200 OK JSON metadata.
		{
			name: "report equal to maxSizeBytes returns 200 OK",
			buildRequest: func(_ *ReportUploadStore, grant ReportUploadGrant, _ *time.Time) (*http.Request, string) {
				req := httptest.NewRequest(http.MethodPut, grant.URL, strings.NewReader("# Pod `web-0` OK"))
				return req, strings.TrimPrefix(grant.URL, testReportUploadBaseURL)
			},
			wantStatus:        http.StatusOK,
			wantSuccess:       true,
			wantSizeBytes:     16,
			wantStoredContent: "# Pod `web-0` OK",
		},
		// Accepts a chunked request without Content-Length when within maxSizeBytes.
		{
			name: "chunked valid report without Content-Length returns 200 OK",
			buildRequest: func(_ *ReportUploadStore, grant ReportUploadGrant, _ *time.Time) (*http.Request, string) {
				req := httptest.NewRequest(http.MethodPut, grant.URL, strings.NewReader("chunked report"))
				req.ContentLength = -1
				return req, strings.TrimPrefix(grant.URL, testReportUploadBaseURL)
			},
			wantStatus:        http.StatusOK,
			wantSuccess:       true,
			wantSizeBytes:     14,
			wantStoredContent: "chunked report",
		},
		// Rejects an empty body with Content-Length 0 using 400 Bad Request before consuming the token.
		{
			name: "empty body with Content-Length 0 returns 400",
			buildRequest: func(_ *ReportUploadStore, grant ReportUploadGrant, _ *time.Time) (*http.Request, string) {
				req := httptest.NewRequest(http.MethodPut, grant.URL, strings.NewReader(""))
				return req, strings.TrimPrefix(grant.URL, testReportUploadBaseURL)
			},
			wantStatus:    http.StatusBadRequest,
			wantErrorBody: `{"error":"the report is empty"}`,
			wantLookupErr: ErrPendingReportUpload,
		},
		// Rejects an empty chunked body with Content-Length -1 using 400 Bad Request.
		{
			name: "empty chunked body returns 400",
			buildRequest: func(_ *ReportUploadStore, grant ReportUploadGrant, _ *time.Time) (*http.Request, string) {
				req := httptest.NewRequest(http.MethodPut, grant.URL, strings.NewReader(""))
				req.ContentLength = -1
				return req, strings.TrimPrefix(grant.URL, testReportUploadBaseURL)
			},
			wantStatus:    http.StatusBadRequest,
			wantErrorBody: `{"error":"the report is empty"}`,
			wantLookupErr: ErrPendingReportUpload,
		},
		// Rejects a whitespace-only report with 400 Bad Request.
		{
			name: "whitespace-only report returns 400",
			buildRequest: func(_ *ReportUploadStore, grant ReportUploadGrant, _ *time.Time) (*http.Request, string) {
				req := httptest.NewRequest(http.MethodPut, grant.URL, strings.NewReader(" \t\r\n"))
				return req, strings.TrimPrefix(grant.URL, testReportUploadBaseURL)
			},
			wantStatus:    http.StatusBadRequest,
			wantErrorBody: `{"error":"the report must not be whitespace-only"}`,
			wantLookupErr: ErrPendingReportUpload,
		},
		// Rejects invalid UTF-8 bytes with 400 Bad Request.
		{
			name: "invalid UTF-8 payload returns 400",
			buildRequest: func(_ *ReportUploadStore, grant ReportUploadGrant, _ *time.Time) (*http.Request, string) {
				req := httptest.NewRequest(http.MethodPut, grant.URL, strings.NewReader(string([]byte{0xff, 0xfe, 'a'})))
				return req, strings.TrimPrefix(grant.URL, testReportUploadBaseURL)
			},
			wantStatus:    http.StatusBadRequest,
			wantErrorBody: `{"error":"the report must be valid UTF-8 text"}`,
			wantLookupErr: ErrPendingReportUpload,
		},
		// Rejects oversized declared Content-Length with 413 Request Entity Too Large.
		{
			name: "oversized Content-Length returns 413",
			buildRequest: func(_ *ReportUploadStore, grant ReportUploadGrant, _ *time.Time) (*http.Request, string) {
				req := httptest.NewRequest(http.MethodPut, grant.URL, strings.NewReader("0123456789abcdefX"))
				return req, strings.TrimPrefix(grant.URL, testReportUploadBaseURL)
			},
			wantStatus:    http.StatusRequestEntityTooLarge,
			wantErrorBody: `{"error":"the report is 17 bytes, which exceeds the limit of 16 bytes"}`,
			wantLookupErr: ErrPendingReportUpload,
		},
		// Rejects oversized streamed body with unknown Content-Length using 413 Request Entity Too Large.
		{
			name: "oversized chunked body returns 413",
			buildRequest: func(_ *ReportUploadStore, grant ReportUploadGrant, _ *time.Time) (*http.Request, string) {
				req := httptest.NewRequest(http.MethodPut, grant.URL, strings.NewReader("0123456789abcdefX"))
				req.ContentLength = -1
				return req, strings.TrimPrefix(grant.URL, testReportUploadBaseURL)
			},
			wantStatus:    http.StatusRequestEntityTooLarge,
			wantErrorBody: `{"error":"the report exceeds the limit of 16 bytes"}`,
			wantLookupErr: ErrPendingReportUpload,
		},
		// Rejects a request whose body ends before its declared Content-Length with 400 Bad Request.
		{
			name: "incomplete body shorter than Content-Length returns 400",
			buildRequest: func(_ *ReportUploadStore, grant ReportUploadGrant, _ *time.Time) (*http.Request, string) {
				req := httptest.NewRequest(http.MethodPut, grant.URL, strings.NewReader("short"))
				req.ContentLength = 12
				return req, strings.TrimPrefix(grant.URL, testReportUploadBaseURL)
			},
			wantStatus:    http.StatusBadRequest,
			wantErrorBody: `{"error":"request body ended before Content-Length bytes were received"}`,
			wantLookupErr: ErrPendingReportUpload,
		},
		// Rejects a body read failure with 400 Bad Request.
		{
			name: "body read error returns 400",
			buildRequest: func(_ *ReportUploadStore, grant ReportUploadGrant, _ *time.Time) (*http.Request, string) {
				req := httptest.NewRequest(http.MethodPut, grant.URL, reportUploadFuncReader{
					readFn: func([]byte) (int, error) {
						return 0, errors.New("connection reset")
					},
				})
				req.ContentLength = -1
				return req, strings.TrimPrefix(grant.URL, testReportUploadBaseURL)
			},
			wantStatus:    http.StatusBadRequest,
			wantErrorBody: `{"error":"failed to read the report: connection reset"}`,
			wantLookupErr: ErrPendingReportUpload,
		},
		// Rejects an unknown upload token with 404 Not Found.
		{
			name: "unknown upload token returns 404",
			buildRequest: func(_ *ReportUploadStore, grant ReportUploadGrant, _ *time.Time) (*http.Request, string) {
				req := httptest.NewRequest(http.MethodPut, grant.URL, strings.NewReader("# Report"))
				return req, "unknown-token"
			},
			wantStatus:    http.StatusNotFound,
			wantErrorBody: `{"error":"unknown report upload URL. Request a new upload URL."}`,
			wantLookupErr: ErrPendingReportUpload,
		},
		// Rejects an expired upload token with 410 Gone and cleans up the entry.
		{
			name: "expired upload token returns 410",
			buildRequest: func(_ *ReportUploadStore, grant ReportUploadGrant, clock *time.Time) (*http.Request, string) {
				*clock = clock.Add(10 * time.Minute)
				req := httptest.NewRequest(http.MethodPut, grant.URL, strings.NewReader("# Report"))
				return req, strings.TrimPrefix(grant.URL, testReportUploadBaseURL)
			},
			wantStatus:    http.StatusGone,
			wantErrorBody: `{"error":"report upload URL has expired. Request a new upload URL."}`,
			wantLookupErr: ErrUnknownReportUpload,
		},
		// Returns 410 Gone when the grant expires while the request body is being streamed.
		{
			name: "grant expiring during body read returns 410",
			buildRequest: func(_ *ReportUploadStore, grant ReportUploadGrant, clock *time.Time) (*http.Request, string) {
				done := false
				req := httptest.NewRequest(http.MethodPut, grant.URL, reportUploadFuncReader{
					readFn: func(p []byte) (int, error) {
						if done {
							return 0, io.EOF
						}
						done = true
						*clock = clock.Add(10 * time.Minute)
						return copy(p, "# Slow report"), io.EOF
					},
				})
				req.ContentLength = -1
				return req, strings.TrimPrefix(grant.URL, testReportUploadBaseURL)
			},
			wantStatus:    http.StatusGone,
			wantErrorBody: `{"error":"report upload URL has expired. Request a new upload URL."}`,
			wantLookupErr: ErrUnknownReportUpload,
		},
		// Returns 404 Not Found when the pending grant is evicted while the request body is being streamed.
		{
			name: "grant evicted during body read returns 404",
			buildRequest: func(store *ReportUploadStore, grant ReportUploadGrant, _ *time.Time) (*http.Request, string) {
				store.maxEntries = 1
				done := false
				req := httptest.NewRequest(http.MethodPut, grant.URL, reportUploadFuncReader{
					readFn: func(p []byte) (int, error) {
						if done {
							return 0, io.EOF
						}
						done = true
						store.Issue()
						return copy(p, "# Evicted"), io.EOF
					},
				})
				req.ContentLength = -1
				return req, strings.TrimPrefix(grant.URL, testReportUploadBaseURL)
			},
			wantStatus:    http.StatusNotFound,
			wantErrorBody: `{"error":"unknown report upload URL. Request a new upload URL."}`,
			wantLookupErr: ErrUnknownReportUpload,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
			store := NewReportUploadStore(testReportUploadBaseURL, testMaxReportBytes, 10*time.Minute)
			store.now = func() time.Time { return now }
			grant := store.Issue()
			req, token := tc.buildRequest(store, grant, &now)
			rec := httptest.NewRecorder()

			store.ServeUpload(rec, req, token)

			storedContent, lookupErr := store.Lookup(grant.ReportUploadID)
			wantBody := tc.wantErrorBody
			if tc.wantSuccess {
				raw, err := json.Marshal(reportUploadResponse{
					ReportUploadID: grant.ReportUploadID,
					Status:         "UPLOADED",
					SizeBytes:      tc.wantSizeBytes,
				})
				if err != nil {
					t.Fatalf("json.Marshal() unexpected error: %v", err)
				}
				wantBody = string(raw)
			}
			want := uploadOutcome{
				Status:             tc.wantStatus,
				ContentType:        "application/json",
				ContentTypeOptions: "nosniff",
				Body:               wantBody,
				StoredContent:      tc.wantStoredContent,
				LookupErr:          tc.wantLookupErr,
			}
			got := uploadOutcome{
				Status:             rec.Code,
				ContentType:        rec.Header().Get("Content-Type"),
				ContentTypeOptions: rec.Header().Get("X-Content-Type-Options"),
				Body:               strings.TrimSpace(rec.Body.String()),
				StoredContent:      storedContent,
				LookupErr:          lookupErr,
			}
			if diff := cmp.Diff(want, got, cmpopts.EquateErrors()); diff != "" {
				t.Errorf("ServeUpload() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestReportUploadStore_ServeUploadSingleUseAndPreClaimRetry verifies one-time consumption after success and URL preservation on pre-claim size rejections.
func TestReportUploadStore_ServeUploadSingleUseAndPreClaimRetry(t *testing.T) {
	type retryOutcome struct {
		FirstStatus   int
		SecondStatus  int
		StoredContent string
	}

	testCases := []struct {
		name       string
		firstBody  string
		secondBody string
		want       retryOutcome
	}{
		// Rejects a second PUT with 404 Not Found after a successful upload and preserves the first report.
		{
			name:       "rejects second upload after success",
			firstBody:  "# First report",
			secondBody: "# Second",
			want: retryOutcome{
				FirstStatus:   http.StatusOK,
				SecondStatus:  http.StatusNotFound,
				StoredContent: "# First report",
			},
		},
		// Preserves the upload token when Content-Length exceeds maxSizeBytes so a smaller retry succeeds.
		{
			name:       "preserves token after oversized Content-Length 413",
			firstBody:  "0123456789abcdefX",
			secondBody: "# Retry OK",
			want: retryOutcome{
				FirstStatus:   http.StatusRequestEntityTooLarge,
				SecondStatus:  http.StatusOK,
				StoredContent: "# Retry OK",
			},
		},
		// Preserves the upload token when Content-Length is 0 so a non-empty retry succeeds.
		{
			name:       "preserves token after empty Content-Length 400",
			firstBody:  "",
			secondBody: "# Retry OK",
			want: retryOutcome{
				FirstStatus:   http.StatusBadRequest,
				SecondStatus:  http.StatusOK,
				StoredContent: "# Retry OK",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			store := NewReportUploadStore(testReportUploadBaseURL, testMaxReportBytes, time.Hour)
			grant := store.Issue()
			token := strings.TrimPrefix(grant.URL, testReportUploadBaseURL)

			firstRec := httptest.NewRecorder()
			store.ServeUpload(firstRec, httptest.NewRequest(http.MethodPut, grant.URL, strings.NewReader(tc.firstBody)), token)

			secondRec := httptest.NewRecorder()
			store.ServeUpload(secondRec, httptest.NewRequest(http.MethodPut, grant.URL, strings.NewReader(tc.secondBody)), token)

			storedContent, err := store.Lookup(grant.ReportUploadID)
			if err != nil {
				t.Fatalf("Lookup() unexpected error: %v", err)
			}
			got := retryOutcome{
				FirstStatus:   firstRec.Code,
				SecondStatus:  secondRec.Code,
				StoredContent: storedContent,
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("ServeUpload() retry mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestReportUploadStore_ServeUploadConcurrentSingleUse verifies that concurrent PUT requests to one upload URL succeed at most once under -race.
func TestReportUploadStore_ServeUploadConcurrentSingleUse(t *testing.T) {
	workers := 16
	if testing.Short() {
		workers = 8
	}
	store := NewReportUploadStore(testReportUploadBaseURL, testMaxReportBytes, time.Hour)
	grant := store.Issue()
	token := strings.TrimPrefix(grant.URL, testReportUploadBaseURL)
	codes := make([]int, workers)
	ready := make(chan struct{})
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodPut, grant.URL, strings.NewReader("# Concurrent"))
			rec := httptest.NewRecorder()
			ready <- struct{}{}
			<-start
			store.ServeUpload(rec, req, token)
			codes[idx] = rec.Code
		}(i)
	}
	for range workers {
		<-ready
	}

	close(start)
	wg.Wait()

	var okCount, notFoundCount int
	for _, code := range codes {
		switch code {
		case http.StatusOK:
			okCount++
		case http.StatusNotFound:
			notFoundCount++
		default:
			t.Errorf("unexpected status code %d", code)
		}
	}
	if okCount != 1 {
		t.Errorf("okCount = %d, want 1", okCount)
	}
	if notFoundCount != workers-1 {
		t.Errorf("notFoundCount = %d, want %d", notFoundCount, workers-1)
	}
	gotContent, err := store.Lookup(grant.ReportUploadID)
	if err != nil {
		t.Fatalf("Lookup() unexpected error: %v", err)
	}
	if gotContent != "# Concurrent" {
		t.Errorf("Lookup() = %q, want %q", gotContent, "# Concurrent")
	}
}

// TestReportUploadStore_CapacityEviction verifies entry-count and total-byte bounds evict the least-recently-used grants while keeping active entries intact.
func TestReportUploadStore_CapacityEviction(t *testing.T) {
	// Evicts the least-recently-used grant when maxEntries is reached, sparing entries refreshed via Lookup.
	t.Run("maxEntries evicts least-recently-used entry and its upload token", func(t *testing.T) {
		store := NewReportUploadStore(testReportUploadBaseURL, testMaxReportBytes, time.Hour)
		store.maxEntries = 2

		first := store.Issue()
		firstRec := httptest.NewRecorder()
		store.ServeUpload(firstRec, httptest.NewRequest(http.MethodPut, first.URL, strings.NewReader("# One")), strings.TrimPrefix(first.URL, testReportUploadBaseURL))
		if firstRec.Code != http.StatusOK {
			t.Fatalf("first ServeUpload() status = %d, want 200", firstRec.Code)
		}

		second := store.Issue()
		// Touch first so second becomes the least-recently-used entry.
		if _, err := store.Lookup(first.ReportUploadID); err != nil {
			t.Fatalf("Lookup(first) unexpected error: %v", err)
		}

		third := store.Issue()

		firstContent, firstErr := store.Lookup(first.ReportUploadID)
		if firstErr != nil {
			t.Fatalf("Lookup(first) unexpected error after eviction: %v", firstErr)
		}
		if firstContent != "# One" {
			t.Errorf("Lookup(first) = %q, want %q", firstContent, "# One")
		}
		_, secondErr := store.Lookup(second.ReportUploadID)
		if !errors.Is(secondErr, ErrUnknownReportUpload) {
			t.Errorf("Lookup(second) err = %v, want %v", secondErr, ErrUnknownReportUpload)
		}
		secondPutRec := httptest.NewRecorder()
		store.ServeUpload(secondPutRec, httptest.NewRequest(http.MethodPut, second.URL, strings.NewReader("# Two")), strings.TrimPrefix(second.URL, testReportUploadBaseURL))
		if secondPutRec.Code != http.StatusNotFound {
			t.Errorf("PUT evicted second token status = %d, want %d", secondPutRec.Code, http.StatusNotFound)
		}
		_, thirdErr := store.Lookup(third.ReportUploadID)
		if !errors.Is(thirdErr, ErrPendingReportUpload) {
			t.Errorf("Lookup(third) err = %v, want %v", thirdErr, ErrPendingReportUpload)
		}
	})

	// Evicts the oldest uploaded report when maxTotalBytes is exceeded without deleting pending grants.
	t.Run("maxTotalBytes evicts oldest uploaded report while sparing pending grants", func(t *testing.T) {
		store := NewReportUploadStore(testReportUploadBaseURL, testMaxReportBytes, time.Hour)
		store.maxTotalBytes = 12

		pending := store.Issue()
		first := store.Issue()
		firstRec := httptest.NewRecorder()
		store.ServeUpload(firstRec, httptest.NewRequest(http.MethodPut, first.URL, strings.NewReader("12345678")), strings.TrimPrefix(first.URL, testReportUploadBaseURL))
		if firstRec.Code != http.StatusOK {
			t.Fatalf("first ServeUpload() status = %d, want 200", firstRec.Code)
		}

		second := store.Issue()
		secondRec := httptest.NewRecorder()
		store.ServeUpload(secondRec, httptest.NewRequest(http.MethodPut, second.URL, strings.NewReader("abcdefgh")), strings.TrimPrefix(second.URL, testReportUploadBaseURL))
		if secondRec.Code != http.StatusOK {
			t.Fatalf("second ServeUpload() status = %d, want 200", secondRec.Code)
		}

		_, pendingErr := store.Lookup(pending.ReportUploadID)
		if !errors.Is(pendingErr, ErrPendingReportUpload) {
			t.Errorf("Lookup(pending) err = %v, want %v", pendingErr, ErrPendingReportUpload)
		}
		_, firstErr := store.Lookup(first.ReportUploadID)
		if !errors.Is(firstErr, ErrUnknownReportUpload) {
			t.Errorf("Lookup(first) err = %v, want %v", firstErr, ErrUnknownReportUpload)
		}
		secondContent, secondErr := store.Lookup(second.ReportUploadID)
		if secondErr != nil {
			t.Fatalf("Lookup(second) unexpected error: %v", secondErr)
		}
		if secondContent != "abcdefgh" {
			t.Errorf("Lookup(second) = %q, want %q", secondContent, "abcdefgh")
		}
		if store.totalBytes != 8 {
			t.Errorf("store.totalBytes = %d, want 8", store.totalBytes)
		}
	})

	// Evicts pending grants strictly in issuance order when no uploads or lookups refresh their recency.
	t.Run("maxEntries evicts pending grants in issuance order", func(t *testing.T) {
		store := NewReportUploadStore(testReportUploadBaseURL, testMaxReportBytes, time.Hour)
		store.maxEntries = 10

		issued := make([]ReportUploadGrant, 15)
		for i := range issued {
			issued[i] = store.Issue()
		}

		for i, grant := range issued {
			_, err := store.Lookup(grant.ReportUploadID)
			wantErr := ErrPendingReportUpload
			if i < 5 {
				wantErr = ErrUnknownReportUpload
			}
			if !errors.Is(err, wantErr) {
				t.Errorf("Lookup(issued[%d]) err = %v, want %v", i, err, wantErr)
			}
		}
	})

	// Refreshes recency on claimUploadToken so an in-flight upload outlives an older idle pending grant when maxEntries is reached.
	t.Run("in-flight upload claim protects grant from maxEntries eviction", func(t *testing.T) {
		store := NewReportUploadStore(testReportUploadBaseURL, testMaxReportBytes, time.Hour)
		store.maxEntries = 2

		first := store.Issue()
		second := store.Issue()
		done := false
		req := httptest.NewRequest(http.MethodPut, first.URL, reportUploadFuncReader{
			readFn: func(p []byte) (int, error) {
				if done {
					return 0, io.EOF
				}
				done = true
				store.Issue()
				return copy(p, "# In-flight"), io.EOF
			},
		})
		req.ContentLength = -1
		rec := httptest.NewRecorder()

		store.ServeUpload(rec, req, strings.TrimPrefix(first.URL, testReportUploadBaseURL))

		if rec.Code != http.StatusOK {
			t.Fatalf("ServeUpload(first) status = %d, want 200: %s", rec.Code, rec.Body.String())
		}
		gotFirst, firstErr := store.Lookup(first.ReportUploadID)
		if firstErr != nil {
			t.Fatalf("Lookup(first) unexpected error: %v", firstErr)
		}
		if gotFirst != "# In-flight" {
			t.Errorf("Lookup(first) = %q, want %q", gotFirst, "# In-flight")
		}
		_, secondErr := store.Lookup(second.ReportUploadID)
		if !errors.Is(secondErr, ErrUnknownReportUpload) {
			t.Errorf("Lookup(second) err = %v, want %v", secondErr, ErrUnknownReportUpload)
		}
	})

	// Refreshes recency on storeContent so an upload that finishes later outlives one that completed earlier when maxTotalBytes is exceeded.
	t.Run("storeContent completion order determines byte-budget eviction", func(t *testing.T) {
		store := NewReportUploadStore(testReportUploadBaseURL, testMaxReportBytes, time.Hour)
		store.maxTotalBytes = 16

		first := store.Issue()
		second := store.Issue()
		done := false
		secondStatus := 0
		firstReq := httptest.NewRequest(http.MethodPut, first.URL, reportUploadFuncReader{
			readFn: func(p []byte) (int, error) {
				if done {
					return 0, io.EOF
				}
				done = true
				secondRec := httptest.NewRecorder()
				store.ServeUpload(secondRec, httptest.NewRequest(http.MethodPut, second.URL, strings.NewReader("22222222")), strings.TrimPrefix(second.URL, testReportUploadBaseURL))
				secondStatus = secondRec.Code
				return copy(p, "11111111"), io.EOF
			},
		})
		firstReq.ContentLength = -1
		firstRec := httptest.NewRecorder()
		store.ServeUpload(firstRec, firstReq, strings.TrimPrefix(first.URL, testReportUploadBaseURL))
		if firstRec.Code != http.StatusOK {
			t.Fatalf("ServeUpload(first) status = %d, want 200", firstRec.Code)
		}
		if secondStatus != http.StatusOK {
			t.Fatalf("ServeUpload(second) status = %d, want 200", secondStatus)
		}

		third := store.Issue()
		thirdRec := httptest.NewRecorder()
		store.ServeUpload(thirdRec, httptest.NewRequest(http.MethodPut, third.URL, strings.NewReader("33333333")), strings.TrimPrefix(third.URL, testReportUploadBaseURL))
		if thirdRec.Code != http.StatusOK {
			t.Fatalf("ServeUpload(third) status = %d, want 200", thirdRec.Code)
		}

		gotFirst, firstErr := store.Lookup(first.ReportUploadID)
		if firstErr != nil {
			t.Fatalf("Lookup(first) unexpected error: %v", firstErr)
		}
		if gotFirst != "11111111" {
			t.Errorf("Lookup(first) = %q, want %q", gotFirst, "11111111")
		}
		_, secondErr := store.Lookup(second.ReportUploadID)
		if !errors.Is(secondErr, ErrUnknownReportUpload) {
			t.Errorf("Lookup(second) err = %v, want %v", secondErr, ErrUnknownReportUpload)
		}
	})
}

// TestReportUploadStore_WriteJSONError verifies writeReportUploadJSON handles response writer failures without panicking.
func TestReportUploadStore_WriteJSONError(t *testing.T) {
	store := NewReportUploadStore(testReportUploadBaseURL, testMaxReportBytes, time.Hour)
	req := httptest.NewRequest(http.MethodPut, testReportUploadBaseURL+"missing", strings.NewReader("# Report"))
	w := &failingReportResponseWriter{}

	store.ServeUpload(w, req, "missing")

	if w.status != http.StatusNotFound {
		t.Errorf("status = %d, want %d", w.status, http.StatusNotFound)
	}
	if got := w.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want %q", got, "application/json")
	}
	if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want %q", got, "nosniff")
	}
}
