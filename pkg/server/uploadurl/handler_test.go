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

package uploadurl

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/server/chunkedupload"
	"github.com/GoogleCloudPlatform/khi/pkg/server/upload"
)

const testMaxSizeBytes = 8

// uploadState is the part of an upload result that the handler is expected to change.
type uploadState struct {
	Status         upload.UploadStatus
	FileName       string
	SizeBytes      int64
	HasUploadError bool
}

type handlerTestEnv struct {
	handler   *Handler
	issuer    *Issuer
	store     *upload.UploadFileStore
	provider  upload.UploadFileStoreProvider
	storeDir  string
	uploadDir string
}

func newHandlerTestEnv(t *testing.T, ttl time.Duration, opts ...chunkedupload.ChunkSessionOption) handlerTestEnv {
	t.Helper()
	tempDir := t.TempDir()
	storeDir := filepath.Join(tempDir, "store")
	provider := upload.NewLocalUploadFileStoreProvider(storeDir)
	store := upload.NewUploadFileStore(provider)
	uploadDir := filepath.Join(tempDir, "upload")
	chunkManager := chunkedupload.NewChunkSessionManager(uploadDir, opts...)
	t.Cleanup(chunkManager.Close)
	issuer := NewIssuer(testBaseURL, testMaxSizeBytes, ttl)
	return handlerTestEnv{
		handler:   NewHandler(issuer, upload.NewFileParameterUploadManager(store, chunkManager)),
		issuer:    issuer,
		store:     store,
		provider:  provider,
		storeDir:  storeDir,
		uploadDir: uploadDir,
	}
}

func (e handlerTestEnv) state(t *testing.T, uploadToken upload.UploadToken) uploadState {
	t.Helper()
	result, err := e.store.GetResult(uploadToken, nil)
	if err != nil {
		t.Fatalf("GetResult() returned an unexpected error: %v", err)
	}
	return uploadState{
		Status:         result.Status,
		FileName:       result.FileName,
		SizeBytes:      result.SizeBytes,
		HasUploadError: result.UploadError != nil,
	}
}

func TestHandler_ServeUpload(t *testing.T) {
	testCases := []struct {
		name          string
		ttl           time.Duration
		urlToken      func(grant Grant) string
		body          string
		modifyRequest func(r *http.Request)
		wantStatus    int
		wantResponse  string
		wantState     uploadState
		wantContent   string
	}{
		{
			name:         "stores the body and reports it as processing",
			ttl:          time.Hour,
			body:         "hello",
			wantStatus:   http.StatusOK,
			wantResponse: `{"fieldId":"field-1","status":"PROCESSING","sizeBytes":5}`,
			wantState:    uploadState{Status: upload.UploadStatusCompleted, SizeBytes: 5},
			wantContent:  "hello",
		},
		{
			name:         "accepts a body of exactly the maximum size",
			ttl:          time.Hour,
			body:         "12345678",
			wantStatus:   http.StatusOK,
			wantResponse: `{"fieldId":"field-1","status":"PROCESSING","sizeBytes":8}`,
			wantState:    uploadState{Status: upload.UploadStatusCompleted, SizeBytes: 8},
			wantContent:  "12345678",
		},
		{
			name: "rejects a URL token that was never issued",
			ttl:  time.Hour,
			urlToken: func(grant Grant) string {
				return "not-issued"
			},
			body:         "hello",
			wantStatus:   http.StatusNotFound,
			wantResponse: `{"error":"unknown upload URL. Request a new upload URL."}`,
			wantState:    uploadState{Status: upload.UploadStatusWaiting},
		},
		{
			name:         "rejects an expired URL",
			ttl:          0,
			body:         "hello",
			wantStatus:   http.StatusGone,
			wantResponse: `{"error":"upload URL has expired. Request a new upload URL."}`,
			wantState:    uploadState{Status: upload.UploadStatusWaiting},
		},
		{
			name: "rejects a request without Content-Length",
			ttl:  time.Hour,
			body: "hello",
			modifyRequest: func(r *http.Request) {
				r.ContentLength = -1
			},
			wantStatus:   http.StatusLengthRequired,
			wantResponse: `{"error":"the Content-Length header is required"}`,
			wantState:    uploadState{Status: upload.UploadStatusWaiting},
		},
		{
			name:         "rejects an empty body",
			ttl:          time.Hour,
			body:         "",
			wantStatus:   http.StatusBadRequest,
			wantResponse: `{"error":"the file is empty"}`,
			wantState:    uploadState{Status: upload.UploadStatusWaiting},
		},
		{
			name:         "rejects a body larger than the maximum size",
			ttl:          time.Hour,
			body:         "123456789",
			wantStatus:   http.StatusRequestEntityTooLarge,
			wantResponse: `{"error":"the file is 9 bytes, which exceeds the limit of 8 bytes"}`,
			wantState:    uploadState{Status: upload.UploadStatusWaiting},
		},
		{
			name: "records a failure when the body is shorter than Content-Length",
			ttl:  time.Hour,
			body: "hello",
			modifyRequest: func(r *http.Request) {
				r.ContentLength = 8
			},
			wantStatus:   http.StatusBadRequest,
			wantResponse: `{"error":"failed to store the file: request body ended before Content-Length bytes were received: unexpected EOF"}`,
			wantState:    uploadState{Status: upload.UploadStatusWaiting, HasUploadError: true},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			env := newHandlerTestEnv(t, tc.ttl)
			uploadToken := env.store.GetUploadToken("upload-token-1", nil, "field-1")
			grant := env.issuer.Issue(uploadToken.GetID(), "field-1")
			urlToken := strings.TrimPrefix(grant.URL, testBaseURL)
			if tc.urlToken != nil {
				urlToken = tc.urlToken(grant)
			}
			req := httptest.NewRequest(http.MethodPut, grant.URL, strings.NewReader(tc.body))
			if tc.modifyRequest != nil {
				tc.modifyRequest(req)
			}
			rec := httptest.NewRecorder()

			env.handler.ServeUpload(rec, req, urlToken)

			if rec.Code != tc.wantStatus {
				t.Errorf("status code = %d, want %d", rec.Code, tc.wantStatus)
			}
			if got := strings.TrimSpace(rec.Body.String()); got != tc.wantResponse {
				t.Errorf("response body = %s, want %s", got, tc.wantResponse)
			}
			if diff := cmp.Diff(tc.wantState, env.state(t, uploadToken)); diff != "" {
				t.Errorf("upload state mismatch (-want +got):\n%s", diff)
			}
			if tc.wantContent == "" {
				return
			}
			reader, err := env.provider.Read(uploadToken)
			if err != nil {
				t.Fatalf("Read() returned an unexpected error: %v", err)
			}
			defer reader.Close()
			content, err := io.ReadAll(reader)
			if err != nil {
				t.Fatalf("ReadAll() returned an unexpected error: %v", err)
			}
			if string(content) != tc.wantContent {
				t.Errorf("stored content = %q, want %q", content, tc.wantContent)
			}
		})
	}
}

func TestHandler_ServeUploadOnlyWritesItsOwnField(t *testing.T) {
	env := newHandlerTestEnv(t, time.Hour)
	tokenA := env.store.GetUploadToken("upload-token-a", nil, "field-a")
	tokenB := env.store.GetUploadToken("upload-token-b", nil, "field-b")
	grant := env.issuer.Issue(tokenA.GetID(), "field-a")
	req := httptest.NewRequest(http.MethodPut, grant.URL, strings.NewReader("hello"))
	rec := httptest.NewRecorder()

	env.handler.ServeUpload(rec, req, strings.TrimPrefix(grant.URL, testBaseURL))

	if rec.Code != http.StatusOK {
		t.Fatalf("status code = %d, want %d", rec.Code, http.StatusOK)
	}
	if diff := cmp.Diff(uploadState{Status: upload.UploadStatusCompleted, SizeBytes: 5}, env.state(t, tokenA)); diff != "" {
		t.Errorf("state of the target field mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(uploadState{Status: upload.UploadStatusWaiting}, env.state(t, tokenB)); diff != "" {
		t.Errorf("state of the other field mismatch (-want +got):\n%s", diff)
	}
}

func TestHandler_ServeUploadAcceptsOneUploadPerURL(t *testing.T) {
	testCases := []struct {
		name             string
		firstBody        string
		wantFirstStatus  int
		wantSecondStatus int
		wantState        uploadState
	}{
		{
			name:             "a URL that stored a file rejects another upload",
			firstBody:        "hello",
			wantFirstStatus:  http.StatusOK,
			wantSecondStatus: http.StatusNotFound,
			wantState:        uploadState{Status: upload.UploadStatusCompleted, SizeBytes: 5},
		},
		{
			name:             "a URL whose request was rejected by the size checks accepts another upload",
			firstBody:        "",
			wantFirstStatus:  http.StatusBadRequest,
			wantSecondStatus: http.StatusOK,
			wantState:        uploadState{Status: upload.UploadStatusCompleted, SizeBytes: 3},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			env := newHandlerTestEnv(t, time.Hour)
			uploadToken := env.store.GetUploadToken("upload-token-1", nil, "field-1")
			grant := env.issuer.Issue(uploadToken.GetID(), "field-1")
			urlToken := strings.TrimPrefix(grant.URL, testBaseURL)
			first := httptest.NewRecorder()
			env.handler.ServeUpload(first, httptest.NewRequest(http.MethodPut, grant.URL, strings.NewReader(tc.firstBody)), urlToken)
			if first.Code != tc.wantFirstStatus {
				t.Fatalf("status code of the first upload = %d, want %d", first.Code, tc.wantFirstStatus)
			}
			rec := httptest.NewRecorder()

			env.handler.ServeUpload(rec, httptest.NewRequest(http.MethodPut, grant.URL, strings.NewReader("abc")), urlToken)

			if rec.Code != tc.wantSecondStatus {
				t.Errorf("status code of the second upload = %d, want %d", rec.Code, tc.wantSecondStatus)
			}
			if diff := cmp.Diff(tc.wantState, env.state(t, uploadToken)); diff != "" {
				t.Errorf("upload state mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestHandler_ServeUploadRecordsSessionStartFailure(t *testing.T) {
	env := newHandlerTestEnv(t, time.Hour)
	// A regular file at the upload directory path makes creating the chunk session fail.
	if err := os.WriteFile(env.uploadDir, nil, 0o644); err != nil {
		t.Fatalf("WriteFile() returned an unexpected error: %v", err)
	}
	uploadToken := env.store.GetUploadToken("upload-token-1", nil, "field-1")
	grant := env.issuer.Issue(uploadToken.GetID(), "field-1")
	req := httptest.NewRequest(http.MethodPut, grant.URL, strings.NewReader("hello"))
	rec := httptest.NewRecorder()

	env.handler.ServeUpload(rec, req, strings.TrimPrefix(grant.URL, testBaseURL))

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status code = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	wantState := uploadState{Status: upload.UploadStatusWaiting, HasUploadError: true}
	if diff := cmp.Diff(wantState, env.state(t, uploadToken)); diff != "" {
		t.Errorf("upload state mismatch (-want +got):\n%s", diff)
	}
}

// TestHandler_ServeUploadMultiChunk verifies that ServeUpload streams multi-chunk bodies and sets the JSON content type.
func TestHandler_ServeUploadMultiChunk(t *testing.T) {
	env := newHandlerTestEnv(t, time.Hour, chunkedupload.WithSuggestedChunkSize(3), chunkedupload.WithMaxChunkSize(3))
	uploadToken := env.store.GetUploadToken("upload-token-1", nil, "field-1")
	grant := env.issuer.Issue(uploadToken.GetID(), "field-1")
	req := httptest.NewRequest(http.MethodPut, grant.URL, strings.NewReader("12345678"))
	rec := httptest.NewRecorder()

	env.handler.ServeUpload(rec, req, strings.TrimPrefix(grant.URL, testBaseURL))

	if rec.Code != http.StatusOK {
		t.Fatalf("status code = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want %q", got, "application/json")
	}
	wantResponse := `{"fieldId":"field-1","status":"PROCESSING","sizeBytes":8}`
	if got := strings.TrimSpace(rec.Body.String()); got != wantResponse {
		t.Errorf("response body = %s, want %s", got, wantResponse)
	}
	wantState := uploadState{Status: upload.UploadStatusCompleted, SizeBytes: 8}
	if diff := cmp.Diff(wantState, env.state(t, uploadToken)); diff != "" {
		t.Errorf("upload state mismatch (-want +got):\n%s", diff)
	}
	reader, err := env.provider.Read(uploadToken)
	if err != nil {
		t.Fatalf("Read() unexpected error: %v", err)
	}
	defer reader.Close()
	content, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("ReadAll() unexpected error: %v", err)
	}
	if string(content) != "12345678" {
		t.Errorf("stored content = %q, want %q", content, "12345678")
	}
}

// TestHandler_ServeUploadStoreFailures verifies storeBody error handling and upload failure recording.
func TestHandler_ServeUploadStoreFailures(t *testing.T) {
	testCases := []struct {
		name               string
		opts               []chunkedupload.ChunkSessionOption
		prepare            func(t *testing.T, env handlerTestEnv)
		body               string
		modifyRequest      func(r *http.Request)
		wantStatus         int
		wantResponsePrefix string
		wantState          uploadState
	}{
		// Rejects a nil request body with BadRequest and records the upload failure.
		{
			name: "nil body",
			modifyRequest: func(r *http.Request) {
				r.Body = nil
				r.ContentLength = 5
			},
			wantStatus:         http.StatusBadRequest,
			wantResponsePrefix: `{"error":"failed to store the file: request body ended before Content-Length bytes were received: request body is nil"}`,
			wantState:          uploadState{Status: upload.UploadStatusWaiting, HasUploadError: true},
		},
		// Rejects a negative suggested chunk size with InternalServerError and records the upload failure.
		{
			name:               "negative suggested chunk size",
			opts:               []chunkedupload.ChunkSessionOption{chunkedupload.WithSuggestedChunkSize(-1)},
			body:               "hello",
			wantStatus:         http.StatusInternalServerError,
			wantResponsePrefix: `{"error":"failed to store the file: invalid suggested chunk size -1"}`,
			wantState:          uploadState{Status: upload.UploadStatusWaiting, HasUploadError: true},
		},
		// Rejects a zero suggested chunk size with InternalServerError and records the upload failure.
		{
			name:               "zero suggested chunk size",
			opts:               []chunkedupload.ChunkSessionOption{chunkedupload.WithSuggestedChunkSize(0)},
			body:               "hello",
			wantStatus:         http.StatusInternalServerError,
			wantResponsePrefix: `{"error":"failed to store the file: invalid suggested chunk size 0"}`,
			wantState:          uploadState{Status: upload.UploadStatusWaiting, HasUploadError: true},
		},
		// Reports WriteChunk failure as InternalServerError and records the upload failure.
		{
			name: "WriteChunk failure",
			opts: []chunkedupload.ChunkSessionOption{
				chunkedupload.WithSuggestedChunkSize(4),
				chunkedupload.WithMaxChunkSize(2),
			},
			body:               "hello",
			wantStatus:         http.StatusInternalServerError,
			wantResponsePrefix: `{"error":"failed to store the file: failed to write upload chunk at offset 0: chunk size exceeds maximum allowed limit"}`,
			wantState:          uploadState{Status: upload.UploadStatusWaiting, HasUploadError: true},
		},
		// Reports CompleteUploadSession failure as InternalServerError and records the upload failure.
		{
			name: "CompleteUploadSession failure",
			prepare: func(t *testing.T, env handlerTestEnv) {
				t.Helper()
				if err := os.MkdirAll(filepath.Join(env.storeDir, "upload-token-1", "blocker"), 0o755); err != nil {
					t.Fatalf("MkdirAll() unexpected error: %v", err)
				}
			},
			body:               "hello",
			wantStatus:         http.StatusInternalServerError,
			wantResponsePrefix: `{"error":"failed to store the file: failed to complete upload session: failed to finalize upload session: failed to persist uploaded file:`,
			wantState:          uploadState{Status: upload.UploadStatusWaiting, HasUploadError: true},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			env := newHandlerTestEnv(t, time.Hour, tc.opts...)
			if tc.prepare != nil {
				tc.prepare(t, env)
			}
			uploadToken := env.store.GetUploadToken("upload-token-1", nil, "field-1")
			grant := env.issuer.Issue(uploadToken.GetID(), "field-1")
			urlToken := strings.TrimPrefix(grant.URL, testBaseURL)
			req := httptest.NewRequest(http.MethodPut, grant.URL, strings.NewReader(tc.body))
			if tc.modifyRequest != nil {
				tc.modifyRequest(req)
			}
			rec := httptest.NewRecorder()

			env.handler.ServeUpload(rec, req, urlToken)

			if rec.Code != tc.wantStatus {
				t.Errorf("status code = %d, want %d", rec.Code, tc.wantStatus)
			}
			if got := strings.TrimSpace(rec.Body.String()); !strings.HasPrefix(got, tc.wantResponsePrefix) {
				t.Errorf("response body = %s, want prefix %s", got, tc.wantResponsePrefix)
			}
			if diff := cmp.Diff(tc.wantState, env.state(t, uploadToken)); diff != "" {
				t.Errorf("upload state mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestHandler_ServeUploadConcurrentSingleUse verifies that concurrent uploads to one URL succeed only once.
func TestHandler_ServeUploadConcurrentSingleUse(t *testing.T) {
	const workers = 8
	env := newHandlerTestEnv(t, time.Hour)
	uploadToken := env.store.GetUploadToken("upload-token-1", nil, "field-1")
	grant := env.issuer.Issue(uploadToken.GetID(), "field-1")
	urlToken := strings.TrimPrefix(grant.URL, testBaseURL)
	codes := make([]int, workers)
	ready := make(chan struct{})
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodPut, grant.URL, strings.NewReader("hello"))
			rec := httptest.NewRecorder()
			ready <- struct{}{}
			<-start
			env.handler.ServeUpload(rec, req, urlToken)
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
	wantState := uploadState{Status: upload.UploadStatusCompleted, SizeBytes: 5}
	if diff := cmp.Diff(wantState, env.state(t, uploadToken)); diff != "" {
		t.Errorf("upload state mismatch (-want +got):\n%s", diff)
	}
	reader, err := env.provider.Read(uploadToken)
	if err != nil {
		t.Fatalf("Read() unexpected error: %v", err)
	}
	defer reader.Close()
	content, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("ReadAll() unexpected error: %v", err)
	}
	if string(content) != "hello" {
		t.Errorf("stored content = %q, want %q", content, "hello")
	}
}
