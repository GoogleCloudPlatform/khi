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

package googledrive

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/oauth2"
	"google.golang.org/api/drive/v3"
	"google.golang.org/api/googleapi"
	"google.golang.org/api/option"

	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud"
	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud/accesstoken"
	"github.com/GoogleCloudPlatform/khi/pkg/server/remotestorage"
)

var _ googlecloud.CallOptionInjectorOption = (*stubHeaderInjectorOption)(nil)

type stubHeaderInjectorOption struct {
	headerName  string
	headerValue string
}

func (o *stubHeaderInjectorOption) ApplyToCallContext(ctx context.Context, _ googlecloud.ResourceContainer) context.Context {
	return ctx
}

func (o *stubHeaderInjectorOption) ApplyToRawHTTPHeader(header http.Header, _ googlecloud.ResourceContainer) {
	header.Set(o.headerName, o.headerValue)
}

type recordedDriveHTTPRequest struct {
	method                    string
	path                      string
	authorization             string
	injectedHeader            string
	supportsAllDrives         string
	includeItemsFromAllDrives string
	q                         string
	orderBy                   string
	pageSize                  string
	pageToken                 string
	alt                       string
	uploadType                string
	uploadContentType         string
}

// TestDriveServiceClient_GetListDownload verifies Shared Drives parameters, OAuth token injection, CallOptionInjector headers, and response parsing.
func TestDriveServiceClient_GetListDownload(t *testing.T) {
	var (
		mu       sync.Mutex
		recorded []recordedDriveHTTPRequest
	)
	modifiedAt := time.Date(2026, 4, 15, 10, 20, 30, 0, time.UTC)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		recorded = append(recorded, captureDriveRequest(r))
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/files/file-1" && r.URL.Query().Get("alt") == "media":
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write([]byte("khi-binary-payload"))
		case r.Method == http.MethodGet && r.URL.Path == "/files/file-1":
			writeTestJSON(t, w, map[string]any{
				"id":           "file-1",
				"name":         "prod.khi",
				"mimeType":     "application/octet-stream",
				"size":         "18",
				"modifiedTime": modifiedAt.Format(time.RFC3339),
				"webViewLink":  "https://drive.google.com/file/d/file-1/view",
				"parents":      []string{"root-1"},
				"trashed":      false,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/files":
			writeTestJSON(t, w, map[string]any{
				"nextPageToken": "page-2",
				"files": []map[string]any{
					{
						"id":           "sub-1",
						"name":         "Subfolder",
						"mimeType":     driveFolderMimeType,
						"modifiedTime": "not-a-timestamp",
						"parents":      []string{"root-1"},
					},
				},
			})
		default:
			http.Error(w, "unexpected route", http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	factory := NewDefaultDriveClientFactory(DefaultClientFactoryConfig{
		TokenSource: oauth2.StaticTokenSource(&oauth2.Token{
			AccessToken: "test-bearer-token",
		}),
		CallOptionInjector: googlecloud.NewCallOptionInjector(&stubHeaderInjectorOption{
			headerName:  "X-Test-Injector",
			headerValue: "applied",
		}),
		ClientOptions: []option.ClientOption{
			option.WithEndpoint(srv.URL),
		},
	})
	client, err := factory.NewClient(context.Background())
	if err != nil {
		t.Fatalf("NewClient() unexpected error: %v", err)
	}

	gotFile, err := client.GetFile(context.Background(), "file-1")
	if err != nil {
		t.Fatalf("GetFile() unexpected error: %v", err)
	}
	gotList, err := client.ListFiles(context.Background(), DriveListParams{
		Query:     "'root-1' in parents",
		OrderBy:   "folder,name",
		PageSize:  25,
		PageToken: "page-1",
	})
	if err != nil {
		t.Fatalf("ListFiles() unexpected error: %v", err)
	}
	if _, err := client.ListFiles(context.Background(), DriveListParams{}); err != nil {
		t.Fatalf("ListFiles(empty) unexpected error: %v", err)
	}
	body, err := client.DownloadFile(context.Background(), "file-1")
	if err != nil {
		t.Fatalf("DownloadFile() unexpected error: %v", err)
	}
	defer body.Close()
	gotBytes, err := io.ReadAll(body)
	if err != nil {
		t.Fatalf("io.ReadAll() unexpected error: %v", err)
	}

	wantFile := &DriveFile{
		ID:           "file-1",
		Name:         "prod.khi",
		MimeType:     "application/octet-stream",
		SizeBytes:    18,
		ModifiedTime: modifiedAt,
		WebViewLink:  "https://drive.google.com/file/d/file-1/view",
		Parents:      []string{"root-1"},
	}
	if diff := cmp.Diff(wantFile, gotFile); diff != "" {
		t.Errorf("GetFile() mismatch (-want +got):\n%s", diff)
	}
	wantList := &DriveListResult{
		NextPageToken: "page-2",
		Files: []*DriveFile{
			{
				ID:       "sub-1",
				Name:     "Subfolder",
				MimeType: driveFolderMimeType,
				Parents:  []string{"root-1"},
			},
		},
	}
	if diff := cmp.Diff(wantList, gotList); diff != "" {
		t.Errorf("ListFiles() mismatch (-want +got):\n%s", diff)
	}
	if string(gotBytes) != "khi-binary-payload" {
		t.Errorf("DownloadFile() payload = %q, want %q", string(gotBytes), "khi-binary-payload")
	}
	wantRequests := []recordedDriveHTTPRequest{
		{
			method:            http.MethodGet,
			path:              "/files/file-1",
			authorization:     "Bearer test-bearer-token",
			injectedHeader:    "applied",
			supportsAllDrives: "true",
			alt:               "json",
		},
		{
			method:                    http.MethodGet,
			path:                      "/files",
			authorization:             "Bearer test-bearer-token",
			injectedHeader:            "applied",
			supportsAllDrives:         "true",
			includeItemsFromAllDrives: "true",
			q:                         "'root-1' in parents",
			orderBy:                   "folder,name",
			pageSize:                  "25",
			pageToken:                 "page-1",
			alt:                       "json",
		},
		{
			method:                    http.MethodGet,
			path:                      "/files",
			authorization:             "Bearer test-bearer-token",
			injectedHeader:            "applied",
			supportsAllDrives:         "true",
			includeItemsFromAllDrives: "true",
			alt:                       "json",
		},
		{
			method:            http.MethodGet,
			path:              "/files/file-1",
			authorization:     "Bearer test-bearer-token",
			injectedHeader:    "applied",
			supportsAllDrives: "true",
			alt:               "media",
		},
	}
	mu.Lock()
	defer mu.Unlock()
	if diff := cmp.Diff(wantRequests, recorded, cmp.AllowUnexported(recordedDriveHTTPRequest{})); diff != "" {
		t.Errorf("HTTP requests mismatch (-want +got):\n%s", diff)
	}
}

// TestDriveServiceClient_ResumableCreateAndUpdate verifies resumable chunked uploads, Shared Drives flags, and ProgressUpdater notifications.
func TestDriveServiceClient_ResumableCreateAndUpdate(t *testing.T) {
	testCases := []struct {
		name            string
		isUpdate        bool
		mimeType        string
		wantMethod      string
		wantInitPath    string
		wantContentType string
		wantID          string
	}{
		// Performs multi-chunk resumable CreateFile upload with supportsAllDrives=true and default archive MIME type.
		{
			name:            "resumable create file",
			isUpdate:        false,
			mimeType:        "",
			wantMethod:      http.MethodPost,
			wantInitPath:    "/upload/drive/v3/files",
			wantContentType: defaultArchiveMimeType,
			wantID:          "created-1",
		},
		// Performs multi-chunk resumable UpdateFile upload with supportsAllDrives=true and explicit custom MIME type.
		{
			name:            "resumable update file",
			isUpdate:        true,
			mimeType:        "application/x-khi",
			wantMethod:      http.MethodPatch,
			wantInitPath:    "/upload/drive/v3/files/existing-1",
			wantContentType: "application/x-khi",
			wantID:          "existing-1",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var (
				mu             sync.Mutex
				initReq        recordedDriveHTTPRequest
				uploadedChunks bytes.Buffer
				progressCalls  int
				lastCurrent    int64
			)
			payload := bytes.Repeat([]byte("A"), 300*1024)
			var srv *httptest.Server
			srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				if r.URL.Path == tc.wantInitPath {
					initReq = captureDriveRequest(r)
					w.Header().Set("Location", srv.URL+"/upload-session/1")
					w.WriteHeader(http.StatusOK)
					return
				}
				if r.URL.Path == "/upload-session/1" {
					chunk, _ := io.ReadAll(r.Body)
					uploadedChunks.Write(chunk)
					if uploadedChunks.Len() < len(payload) {
						w.Header().Set("X-Http-Status-Code-Override", "308")
						w.Header().Set("Range", fmt.Sprintf("bytes=0-%d", uploadedChunks.Len()-1))
						w.WriteHeader(http.StatusOK)
						return
					}
					w.Header().Set("Content-Type", "application/json")
					writeTestJSON(t, w, map[string]any{
						"id":       tc.wantID,
						"name":     "cluster.khi",
						"mimeType": defaultArchiveMimeType,
						"size":     "307200",
						"parents":  []string{"folder-1"},
					})
					return
				}
				http.Error(w, "unexpected upload path", http.StatusNotFound)
			}))
			t.Cleanup(srv.Close)

			factory := NewDefaultDriveClientFactory(DefaultClientFactoryConfig{
				TokenSource: oauth2.StaticTokenSource(&oauth2.Token{
					AccessToken: "upload-token",
				}),
				CallOptionInjector: googlecloud.NewCallOptionInjector(&stubHeaderInjectorOption{
					headerName:  "X-Test-Injector",
					headerValue: "upload",
				}),
				ClientOptions: []option.ClientOption{
					option.WithEndpoint(srv.URL),
				},
			})
			factory.chunkSize = 256 * 1024
			client, err := factory.NewClient(context.Background())
			if err != nil {
				t.Fatalf("NewClient() unexpected error: %v", err)
			}

			params := DriveUploadParams{
				Name:           "cluster.khi",
				ParentFolderID: "folder-1",
				FileID:         "existing-1",
				MimeType:       tc.mimeType,
				Body:           bytes.NewReader(payload),
				OnProgress: func(currentBytes int64, _ int64) {
					mu.Lock()
					progressCalls++
					lastCurrent = currentBytes
					mu.Unlock()
				},
			}
			var gotFile *DriveFile
			if tc.isUpdate {
				gotFile, err = client.UpdateFile(context.Background(), params)
			} else {
				gotFile, err = client.CreateFile(context.Background(), params)
			}

			if err != nil {
				t.Fatalf("upload unexpected error: %v", err)
			}
			wantFile := &DriveFile{
				ID:        tc.wantID,
				Name:      "cluster.khi",
				MimeType:  defaultArchiveMimeType,
				SizeBytes: int64(len(payload)),
				Parents:   []string{"folder-1"},
			}
			if diff := cmp.Diff(wantFile, gotFile); diff != "" {
				t.Errorf("uploaded DriveFile mismatch (-want +got):\n%s", diff)
			}
			mu.Lock()
			defer mu.Unlock()
			if initReq.method != tc.wantMethod {
				t.Errorf("init method = %q, want %q", initReq.method, tc.wantMethod)
			}
			if initReq.supportsAllDrives != "true" {
				t.Errorf("supportsAllDrives = %q, want %q", initReq.supportsAllDrives, "true")
			}
			if initReq.uploadType != "resumable" {
				t.Errorf("uploadType = %q, want %q", initReq.uploadType, "resumable")
			}
			if initReq.uploadContentType != tc.wantContentType {
				t.Errorf("X-Upload-Content-Type = %q, want %q", initReq.uploadContentType, tc.wantContentType)
			}
			if initReq.injectedHeader != "upload" {
				t.Errorf("injectedHeader = %q, want %q", initReq.injectedHeader, "upload")
			}
			if uploadedChunks.Len() != len(payload) {
				t.Errorf("uploaded byte count = %d, want %d", uploadedChunks.Len(), len(payload))
			}
			if progressCalls == 0 {
				t.Errorf("progressCalls = 0, want > 0")
			}
			if lastCurrent != int64(len(payload)) {
				t.Errorf("lastCurrent = %d, want %d", lastCurrent, len(payload))
			}
		})
	}
}

// TestDriveServiceClient_HTTPErrors verifies that Drive HTTP error responses are translated to remotestorage sentinel errors across all methods.
func TestDriveServiceClient_HTTPErrors(t *testing.T) {
	testCases := []struct {
		name       string
		statusCode int
		call       func(ctx context.Context, client DriveClient) error
		wantErr    error
	}{
		// Maps HTTP 401 on GetFile to ErrUnauthenticated and HTTP 401 on DownloadFile to ErrUnauthenticated.
		{
			name:       "GetFile and DownloadFile 401 map to ErrUnauthenticated",
			statusCode: http.StatusUnauthorized,
			call: func(ctx context.Context, client DriveClient) error {
				if _, err := client.GetFile(ctx, "file-1"); !errors.Is(err, remotestorage.ErrUnauthenticated) {
					return err
				}
				_, err := client.DownloadFile(ctx, "file-1")
				return err
			},
			wantErr: remotestorage.ErrUnauthenticated,
		},
		// Maps HTTP 403 on ListFiles to ErrPermissionDenied.
		{
			name:       "ListFiles 403 maps to ErrPermissionDenied",
			statusCode: http.StatusForbidden,
			call: func(ctx context.Context, client DriveClient) error {
				_, err := client.ListFiles(ctx, DriveListParams{})
				return err
			},
			wantErr: remotestorage.ErrPermissionDenied,
		},
		// Maps HTTP 400 on CreateFile to ErrInvalidArgument.
		{
			name:       "CreateFile 400 maps to ErrInvalidArgument",
			statusCode: http.StatusBadRequest,
			call: func(ctx context.Context, client DriveClient) error {
				_, err := client.CreateFile(ctx, DriveUploadParams{
					Name:           "a.khi",
					ParentFolderID: "root",
					Body:           strings.NewReader("data"),
				})
				return err
			},
			wantErr: remotestorage.ErrInvalidArgument,
		},
		// Maps HTTP 403 on UpdateFile to ErrPermissionDenied.
		{
			name:       "UpdateFile 403 maps to ErrPermissionDenied",
			statusCode: http.StatusForbidden,
			call: func(ctx context.Context, client DriveClient) error {
				_, err := client.UpdateFile(ctx, DriveUploadParams{
					FileID: "file-1",
					Body:   strings.NewReader("data"),
				})
				return err
			},
			wantErr: remotestorage.ErrPermissionDenied,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.statusCode)
				writeTestJSON(t, w, map[string]any{
					"error": map[string]any{
						"code":    tc.statusCode,
						"message": "api failure",
					},
				})
			}))
			t.Cleanup(srv.Close)

			factory := NewDefaultDriveClientFactory(DefaultClientFactoryConfig{
				ClientOptions: []option.ClientOption{
					option.WithEndpoint(srv.URL),
					option.WithoutAuthentication(),
				},
			})
			client, err := factory.NewClient(context.Background())
			if err != nil {
				t.Fatalf("NewClient() unexpected error: %v", err)
			}

			gotErr := tc.call(context.Background(), client)

			if !errors.Is(gotErr, tc.wantErr) {
				t.Errorf("call error = %v, want %v", gotErr, tc.wantErr)
			}
		})
	}
}

// TestDefaultDriveClientFactory_DefaultsAndError verifies default ADC scope selection, runtime override tokens, quota project headers, and NewService error propagation.
func TestDefaultDriveClientFactory_DefaultsAndError(t *testing.T) {
	defaultOnlyFactory := NewDefaultDriveClientFactory(DefaultClientFactoryConfig{})
	defaultOpts := defaultOnlyFactory.buildClientOptions()

	overrideStore := accesstoken.NewStore()
	if err := overrideStore.Update("runtime-override-token"); err != nil {
		t.Fatalf("overrideStore.Update() failed: %v", err)
	}
	var gotAuthHeader, gotQuotaHeader string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuthHeader = r.Header.Get("Authorization")
		gotQuotaHeader = r.Header.Get("X-Goog-User-Project")
		w.Header().Set("Content-Type", "application/json")
		writeTestJSON(t, w, map[string]any{
			"id":       "folder-1",
			"name":     "Shared",
			"mimeType": driveFolderMimeType,
		})
	}))
	t.Cleanup(srv.Close)

	overrideFactory := NewDefaultDriveClientFactory(DefaultClientFactoryConfig{
		AccessTokenStore: overrideStore,
		QuotaProjectID:   "  quota-proj-123  ",
		ClientOptions: []option.ClientOption{
			option.WithEndpoint(srv.URL),
		},
	})
	overrideClient, err := overrideFactory.NewClient(context.Background())
	if err != nil {
		t.Fatalf("NewClient(override) unexpected error: %v", err)
	}
	if _, err := overrideClient.GetFile(context.Background(), "folder-1"); err != nil {
		t.Fatalf("GetFile(override) unexpected error: %v", err)
	}

	emptyStoreFactory := NewDefaultDriveClientFactory(DefaultClientFactoryConfig{
		AccessTokenStore: accesstoken.NewStore(),
	})
	emptyStoreOpts := emptyStoreFactory.buildClientOptions()

	failingFactory := NewDefaultDriveClientFactory(DefaultClientFactoryConfig{
		ClientOptions: []option.ClientOption{
			option.WithCredentialsFile("/nonexistent/google-drive-credentials.json"),
		},
	})
	_, failErr := failingFactory.NewClient(context.Background())

	if defaultOnlyFactory.scope != drive.DriveReadonlyScope {
		t.Errorf("default scope = %q, want %q", defaultOnlyFactory.scope, drive.DriveReadonlyScope)
	}
	if len(defaultOpts) != 1 {
		t.Errorf("len(defaultOpts) = %d, want 1 scope option for ADC fallback", len(defaultOpts))
	}
	if len(emptyStoreOpts) != 1 {
		t.Errorf("len(emptyStoreOpts) = %d, want 1 scope option when AccessTokenStore has no active override", len(emptyStoreOpts))
	}
	if gotAuthHeader != "Bearer runtime-override-token" {
		t.Errorf("Authorization header = %q, want %q", gotAuthHeader, "Bearer runtime-override-token")
	}
	if gotQuotaHeader != "quota-proj-123" {
		t.Errorf("X-Goog-User-Project header = %q, want %q", gotQuotaHeader, "quota-proj-123")
	}
	if failErr == nil {
		t.Fatal("NewClient() error = nil, want error for missing credentials file")
	}
}

// TestMapDriveError verifies mapping of googleapi HTTP errors, OAuth retrieval errors, context errors, and generic errors.
func TestMapDriveError(t *testing.T) {
	testCases := []struct {
		name           string
		input          error
		wantExact      bool
		wantTarget     error
		wantWrapped    bool
		wantSubstrings []string
		wantAbsent     []string
	}{
		// Preserves context.Canceled unwrapped directly.
		{
			name:       "context canceled",
			input:      context.Canceled,
			wantExact:  true,
			wantTarget: context.Canceled,
		},
		// Preserves context.DeadlineExceeded unwrapped directly.
		{
			name:       "context deadline exceeded",
			input:      context.DeadlineExceeded,
			wantExact:  true,
			wantTarget: context.DeadlineExceeded,
		},
		// Maps googleapi HTTP 401 to ErrUnauthenticated.
		{
			name:           "googleapi 401",
			input:          &googleapi.Error{Code: http.StatusUnauthorized, Message: "unauthorized"},
			wantTarget:     remotestorage.ErrUnauthenticated,
			wantSubstrings: []string{"unauthorized"},
		},
		// Maps googleapi HTTP 403 with non-scope reason to ErrPermissionDenied with concise message.
		{
			name: "googleapi 403",
			input: &googleapi.Error{
				Code:    http.StatusForbidden,
				Message: "forbidden",
				Errors: []googleapi.ErrorItem{
					{Reason: "domainPolicy", Message: "forbidden"},
				},
			},
			wantTarget:     remotestorage.ErrPermissionDenied,
			wantSubstrings: []string{"forbidden"},
			wantAbsent:     []string{"Google Drive OAuth scope"},
		},
		// Falls back to HTTP status text when googleapi error message is blank.
		{
			name:           "googleapi 403 empty message falls back to status text",
			input:          &googleapi.Error{Code: http.StatusForbidden, Message: "   "},
			wantTarget:     remotestorage.ErrPermissionDenied,
			wantSubstrings: []string{"Forbidden"},
		},
		// Formats 403 insufficientPermissions reason into a concise Drive OAuth scope hint without raw DebugInfo.
		{
			name: "googleapi 403 insufficientPermissions reason",
			input: &googleapi.Error{
				Code:    http.StatusForbidden,
				Message: "Insufficient Permission",
				Errors: []googleapi.ErrorItem{
					{Reason: "insufficientPermissions", Message: "Insufficient Permission"},
				},
				Body: "gaia_mint_exchange::SCOPE_NOT_PERMITTED",
			},
			wantTarget:     remotestorage.ErrPermissionDenied,
			wantSubstrings: []string{"Google Drive OAuth scope", "gcloud auth application-default login"},
			wantAbsent:     []string{"gaia_mint_exchange"},
		},
		// Detects insufficient authentication scopes from the message text even when Errors slice is empty.
		{
			name: "googleapi 403 insufficient authentication scopes message",
			input: &googleapi.Error{
				Code:    http.StatusForbidden,
				Message: "Request had insufficient authentication scopes.",
			},
			wantTarget:     remotestorage.ErrPermissionDenied,
			wantSubstrings: []string{"Google Drive OAuth scope"},
		},
		// Maps googleapi HTTP 404 to ErrNotFound.
		{
			name:           "googleapi 404",
			input:          &googleapi.Error{Code: http.StatusNotFound, Message: "not found"},
			wantTarget:     remotestorage.ErrNotFound,
			wantSubstrings: []string{"not found"},
		},
		// Maps googleapi HTTP 400 to ErrInvalidArgument.
		{
			name:           "googleapi 400",
			input:          &googleapi.Error{Code: http.StatusBadRequest, Message: "bad request"},
			wantTarget:     remotestorage.ErrInvalidArgument,
			wantSubstrings: []string{"bad request"},
		},
		// Preserves unexpected googleapi status codes without mapping to a client sentinel error.
		{
			name:        "googleapi 503 preserved as generic error",
			input:       &googleapi.Error{Code: http.StatusServiceUnavailable, Message: "unavailable"},
			wantWrapped: true,
		},
		// Maps oauth2.RetrieveError to ErrUnauthenticated.
		{
			name:       "oauth2 retrieve error",
			input:      &oauth2.RetrieveError{ErrorCode: "invalid_grant"},
			wantTarget: remotestorage.ErrUnauthenticated,
		},
		// Wraps arbitrary non-Google errors while preserving the underlying error chain without sentinel mapping.
		{
			name:        "generic error wrapped",
			input:       errors.New("network reset"),
			wantWrapped: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := mapDriveError(tc.input)

			if tc.wantExact && got.Error() != tc.input.Error() {
				t.Errorf("mapDriveError().Error() = %q, want unwrapped %q", got.Error(), tc.input.Error())
			}
			if tc.wantTarget != nil && !errors.Is(got, tc.wantTarget) {
				t.Errorf("mapDriveError() = %v, want errors.Is(_, %v)", got, tc.wantTarget)
			}
			if tc.wantWrapped {
				if !errors.Is(got, tc.input) {
					t.Errorf("mapDriveError() = %v, want wrapped original error %v", got, tc.input)
				}
				if errors.Is(got, remotestorage.ErrUnauthenticated) {
					t.Errorf("mapDriveError() = %v, unexpectedly wrapped ErrUnauthenticated", got)
				}
			}
			for _, substr := range tc.wantSubstrings {
				if !strings.Contains(got.Error(), substr) {
					t.Errorf("mapDriveError().Error() = %q, want substring %q", got.Error(), substr)
				}
			}
			for _, absent := range tc.wantAbsent {
				if strings.Contains(got.Error(), absent) {
					t.Errorf("mapDriveError().Error() = %q, must not contain %q", got.Error(), absent)
				}
			}
		})
	}
}

func captureDriveRequest(r *http.Request) recordedDriveHTTPRequest {
	q := r.URL.Query()
	return recordedDriveHTTPRequest{
		method:                    r.Method,
		path:                      r.URL.Path,
		authorization:             r.Header.Get("Authorization"),
		injectedHeader:            r.Header.Get("X-Test-Injector"),
		supportsAllDrives:         q.Get("supportsAllDrives"),
		includeItemsFromAllDrives: q.Get("includeItemsFromAllDrives"),
		q:                         q.Get("q"),
		orderBy:                   q.Get("orderBy"),
		pageSize:                  q.Get("pageSize"),
		pageToken:                 q.Get("pageToken"),
		alt:                       q.Get("alt"),
		uploadType:                q.Get("uploadType"),
		uploadContentType:         r.Header.Get("X-Upload-Content-Type"),
	}
}

func writeTestJSON(t *testing.T, w http.ResponseWriter, payload any) {
	t.Helper()
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		t.Errorf("json.NewEncoder().Encode() failed: %v", err)
	}
}
