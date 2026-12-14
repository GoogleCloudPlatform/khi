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
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"golang.org/x/oauth2"
	"google.golang.org/api/drive/v3"
	"google.golang.org/api/googleapi"
	"google.golang.org/api/option"

	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud"
	"github.com/GoogleCloudPlatform/khi/pkg/api/googlecloud/accesstoken"
	"github.com/GoogleCloudPlatform/khi/pkg/server/remotestorage"
)

const (
	driveFolderMimeType    = "application/vnd.google-apps.folder"
	defaultArchiveMimeType = "application/octet-stream"
	defaultUploadChunkSize = 8 * 1024 * 1024

	driveFileFields = googleapi.Field("id,name,mimeType,size,modifiedTime,webViewLink,parents,trashed")
	driveListFields = googleapi.Field("nextPageToken,files(id,name,mimeType,size,modifiedTime,webViewLink,parents,trashed)")
)

var (
	_ DriveClient        = (*driveServiceClient)(nil)
	_ DriveClientFactory = (*DefaultDriveClientFactory)(nil)
)

// DriveFile represents the subset of Google Drive v3 file metadata used by Provider.
type DriveFile struct {
	// ID is the unique Google Drive file or folder identifier.
	ID string
	// Name is the display name of the file or folder.
	Name string
	// MimeType is the Google Drive MIME type (for example, application/vnd.google-apps.folder).
	MimeType string
	// SizeBytes is the byte size of the file, or zero for folders or unknown sizes.
	SizeBytes int64
	// ModifiedTime is the last modification timestamp parsed from RFC3339, or zero when unavailable.
	ModifiedTime time.Time
	// WebViewLink is the browser-openable Google Drive URL for the file or folder.
	WebViewLink string
	// Parents lists immediate parent folder IDs reported by Google Drive.
	Parents []string
	// Trashed reports whether the item is currently in the Google Drive trash.
	Trashed bool
}

// DriveListParams configures a Google Drive v3 files.list request.
type DriveListParams struct {
	// Query is the Drive v3 search filter expression ("q").
	Query string
	// OrderBy is the Drive v3 sort expression ("orderBy").
	OrderBy string
	// PageSize requests the maximum number of items to return per page.
	PageSize int64
	// PageToken resumes pagination from a previous DriveListResult.
	PageToken string
}

// DriveListResult holds one page of Google Drive files together with the next page token.
type DriveListResult struct {
	// Files contains the Drive items returned for the requested page.
	Files []*DriveFile
	// NextPageToken carries the pagination cursor for the next page, or empty when exhausted.
	NextPageToken string
}

// DriveUploadParams describes metadata, payload stream, and progress callback for a Drive file upload.
type DriveUploadParams struct {
	// Name is the filename assigned when creating a new Drive file.
	Name string
	// ParentFolderID is the target Drive folder ID when creating a new file.
	ParentFolderID string
	// FileID is the target Drive file ID when replacing media via UpdateFile.
	FileID string
	// MimeType sets the uploaded media Content-Type header; defaults to application/octet-stream when empty.
	MimeType string
	// Body provides the raw bytes streamed to Google Drive.
	Body io.Reader
	// OnProgress optionally receives cumulative bytes uploaded after each resumable upload chunk.
	OnProgress func(currentBytes int64, totalBytes int64)
}

// DriveClient abstracts the Google Drive v3 API operations used by Provider.
type DriveClient interface {
	// GetFile fetches metadata for a single file or folder by ID with Shared Drives enabled.
	GetFile(ctx context.Context, fileID string) (*DriveFile, error)
	// ListFiles lists Drive items matching params with Shared Drives enabled.
	ListFiles(ctx context.Context, params DriveListParams) (*DriveListResult, error)
	// DownloadFile opens a streaming media download for fileID with Shared Drives enabled.
	DownloadFile(ctx context.Context, fileID string) (io.ReadCloser, error)
	// CreateFile uploads a new file into params.ParentFolderID using resumable upload with Shared Drives enabled.
	CreateFile(ctx context.Context, params DriveUploadParams) (*DriveFile, error)
	// UpdateFile replaces the media content of params.FileID using resumable upload with Shared Drives enabled.
	UpdateFile(ctx context.Context, params DriveUploadParams) (*DriveFile, error)
}

// DriveClientFactory creates a DriveClient for servicing a provider operation.
type DriveClientFactory interface {
	// NewClient creates a DriveClient bound to ctx.
	NewClient(ctx context.Context) (DriveClient, error)
}

// DefaultClientFactoryConfig configures credential resolution and API options for DefaultDriveClientFactory.
type DefaultClientFactoryConfig struct {
	// TokenSource supplies OAuth 2.0 access tokens when configured; when nil, AccessTokenStore or Application Default Credentials with Scope are used.
	TokenSource oauth2.TokenSource
	// AccessTokenStore optionally supplies a runtime override access token when TokenSource is nil.
	AccessTokenStore *accesstoken.Store
	// Scope is the Google Drive OAuth 2.0 scope requested for Application Default Credentials when neither TokenSource nor an active AccessTokenStore override is present.
	Scope string
	// QuotaProjectID optionally configures the quota project header on outgoing Google Drive API requests.
	QuotaProjectID string
	// CallOptionInjector optionally injects HTTP headers onto outgoing Google Drive API requests.
	CallOptionInjector *googlecloud.CallOptionInjector
	// ClientOptions appends extra google.golang.org/api/option.ClientOption values to drive.NewService.
	ClientOptions []option.ClientOption
}

// DefaultDriveClientFactory builds DriveClient instances backed by google.golang.org/api/drive/v3.
type DefaultDriveClientFactory struct {
	tokenSource        oauth2.TokenSource
	accessTokenStore   *accesstoken.Store
	scope              string
	quotaProjectID     string
	callOptionInjector *googlecloud.CallOptionInjector
	clientOptions      []option.ClientOption
	chunkSize          int
}

type driveServiceClient struct {
	service            *drive.Service
	callOptionInjector *googlecloud.CallOptionInjector
	chunkSize          int
}

// NewDefaultDriveClientFactory constructs a DefaultDriveClientFactory from cfg.
func NewDefaultDriveClientFactory(cfg DefaultClientFactoryConfig) *DefaultDriveClientFactory {
	scope := cfg.Scope
	if scope == "" {
		scope = drive.DriveReadonlyScope
	}
	return &DefaultDriveClientFactory{
		tokenSource:        cfg.TokenSource,
		accessTokenStore:   cfg.AccessTokenStore,
		scope:              scope,
		quotaProjectID:     strings.TrimSpace(cfg.QuotaProjectID),
		callOptionInjector: cfg.CallOptionInjector,
		clientOptions:      slices.Clone(cfg.ClientOptions),
		chunkSize:          defaultUploadChunkSize,
	}
}

// NewClient constructs a Drive v3 API client using the configured OAuth token source, runtime override token, or ADC fallback.
func (f *DefaultDriveClientFactory) NewClient(ctx context.Context) (DriveClient, error) {
	opts := f.buildClientOptions()
	service, err := drive.NewService(ctx, opts...)
	if err != nil {
		return nil, mapDriveError(err)
	}
	return &driveServiceClient{
		service:            service,
		callOptionInjector: f.callOptionInjector,
		chunkSize:          f.chunkSize,
	}, nil
}

func (f *DefaultDriveClientFactory) buildClientOptions() []option.ClientOption {
	opts := make([]option.ClientOption, 0, len(f.clientOptions)+2)
	if f.tokenSource != nil {
		opts = append(opts, option.WithTokenSource(f.tokenSource))
	} else if tok, overridden := f.snapshotOverrideToken(); overridden {
		opts = append(opts, option.WithTokenSource(oauth2.StaticTokenSource(tok)))
	} else {
		opts = append(opts, option.WithScopes(f.scope))
	}
	if f.quotaProjectID != "" {
		opts = append(opts, option.WithQuotaProject(f.quotaProjectID))
	}
	return append(opts, f.clientOptions...)
}

func (f *DefaultDriveClientFactory) snapshotOverrideToken() (*oauth2.Token, bool) {
	if f.accessTokenStore == nil {
		return nil, false
	}
	tok, overridden, _ := f.accessTokenStore.Snapshot()
	return tok, overridden
}

func (c *driveServiceClient) GetFile(ctx context.Context, fileID string) (*DriveFile, error) {
	call := c.service.Files.Get(fileID).
		Context(ctx).
		SupportsAllDrives(true).
		Fields(driveFileFields)
	c.injectCallOptions(call)
	file, err := call.Do()
	if err != nil {
		return nil, mapDriveError(err)
	}
	return convertDriveFile(file), nil
}

func (c *driveServiceClient) ListFiles(ctx context.Context, params DriveListParams) (*DriveListResult, error) {
	call := c.service.Files.List().
		Context(ctx).
		SupportsAllDrives(true).
		IncludeItemsFromAllDrives(true).
		Fields(driveListFields)
	if params.Query != "" {
		call = call.Q(params.Query)
	}
	if params.OrderBy != "" {
		call = call.OrderBy(params.OrderBy)
	}
	if params.PageSize > 0 {
		call = call.PageSize(params.PageSize)
	}
	if params.PageToken != "" {
		call = call.PageToken(params.PageToken)
	}
	c.injectCallOptions(call)

	list, err := call.Do()
	if err != nil {
		return nil, mapDriveError(err)
	}
	files := make([]*DriveFile, 0, len(list.Files))
	for _, f := range list.Files {
		files = append(files, convertDriveFile(f))
	}
	return &DriveListResult{
		Files:         files,
		NextPageToken: list.NextPageToken,
	}, nil
}

func (c *driveServiceClient) DownloadFile(ctx context.Context, fileID string) (io.ReadCloser, error) {
	call := c.service.Files.Get(fileID).
		Context(ctx).
		SupportsAllDrives(true)
	c.injectCallOptions(call)
	resp, err := call.Download()
	if err != nil {
		return nil, mapDriveError(err)
	}
	return resp.Body, nil
}

func (c *driveServiceClient) CreateFile(ctx context.Context, params DriveUploadParams) (*DriveFile, error) {
	meta := &drive.File{
		Name:    params.Name,
		Parents: []string{params.ParentFolderID},
	}
	call := c.service.Files.Create(meta).
		Context(ctx).
		SupportsAllDrives(true).
		Fields(driveFileFields).
		Media(params.Body, googleapi.ChunkSize(c.chunkSize), googleapi.ContentType(resolveMediaMimeType(params.MimeType)))
	if params.OnProgress != nil {
		call.ProgressUpdater(params.OnProgress)
	}
	c.injectCallOptions(call)

	created, err := call.Do()
	if err != nil {
		return nil, mapDriveError(err)
	}
	return convertDriveFile(created), nil
}

func (c *driveServiceClient) UpdateFile(ctx context.Context, params DriveUploadParams) (*DriveFile, error) {
	call := c.service.Files.Update(params.FileID, &drive.File{}).
		Context(ctx).
		SupportsAllDrives(true).
		Fields(driveFileFields).
		Media(params.Body, googleapi.ChunkSize(c.chunkSize), googleapi.ContentType(resolveMediaMimeType(params.MimeType)))
	if params.OnProgress != nil {
		call.ProgressUpdater(params.OnProgress)
	}
	c.injectCallOptions(call)

	updated, err := call.Do()
	if err != nil {
		return nil, mapDriveError(err)
	}
	return convertDriveFile(updated), nil
}

func (c *driveServiceClient) injectCallOptions(call interface{ Header() http.Header }) {
	if c.callOptionInjector != nil {
		c.callOptionInjector.InjectToCall(call, googlecloud.Project(""))
	}
}

func resolveMediaMimeType(raw string) string {
	if raw == "" {
		return defaultArchiveMimeType
	}
	return raw
}

func convertDriveFile(file *drive.File) *DriveFile {
	var modifiedTime time.Time
	if file.ModifiedTime != "" {
		if parsed, err := time.Parse(time.RFC3339, file.ModifiedTime); err == nil {
			modifiedTime = parsed
		}
	}
	return &DriveFile{
		ID:           file.Id,
		Name:         file.Name,
		MimeType:     file.MimeType,
		SizeBytes:    file.Size,
		ModifiedTime: modifiedTime,
		WebViewLink:  file.WebViewLink,
		Parents:      slices.Clone(file.Parents),
		Trashed:      file.Trashed,
	}
}

// mapDriveError translates Google API HTTP status errors, OAuth token retrieval failures,
// and context cancellation errors into remotestorage sentinel errors.
func mapDriveError(err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}

	var apiErr *googleapi.Error
	if errors.As(err, &apiErr) {
		switch apiErr.Code {
		case http.StatusUnauthorized:
			return fmt.Errorf("%w: %s", remotestorage.ErrUnauthenticated, formatGoogleAPIErrorMessage(apiErr))
		case http.StatusForbidden:
			if isInsufficientDriveScopeError(apiErr) {
				return fmt.Errorf(
					"%w: active credentials lack Google Drive OAuth scope; re-authenticate with Drive access (for ADC, run: gcloud auth application-default login --scopes=https://www.googleapis.com/auth/cloud-platform,https://www.googleapis.com/auth/drive)",
					remotestorage.ErrPermissionDenied,
				)
			}
			return fmt.Errorf("%w: %s", remotestorage.ErrPermissionDenied, formatGoogleAPIErrorMessage(apiErr))
		case http.StatusNotFound:
			return fmt.Errorf("%w: %s", remotestorage.ErrNotFound, formatGoogleAPIErrorMessage(apiErr))
		case http.StatusBadRequest:
			return fmt.Errorf("%w: %s", remotestorage.ErrInvalidArgument, formatGoogleAPIErrorMessage(apiErr))
		default:
			return fmt.Errorf("google drive API error (status %d): %w", apiErr.Code, err)
		}
	}

	var retrieveErr *oauth2.RetrieveError
	if errors.As(err, &retrieveErr) {
		return fmt.Errorf("%w: %w", remotestorage.ErrUnauthenticated, err)
	}

	return fmt.Errorf("google drive request failed: %w", err)
}

func isInsufficientDriveScopeError(apiErr *googleapi.Error) bool {
	for _, item := range apiErr.Errors {
		if strings.EqualFold(item.Reason, "insufficientPermissions") {
			return true
		}
	}
	return strings.Contains(strings.ToLower(apiErr.Message), "insufficient authentication scopes")
}

func formatGoogleAPIErrorMessage(apiErr *googleapi.Error) string {
	if msg := strings.TrimSpace(apiErr.Message); msg != "" {
		return msg
	}
	return http.StatusText(apiErr.Code)
}
