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

package remotestorage

import (
	"context"
	"io"
	"time"
)

const (
	// EntryKindUnspecified indicates an entry whose kind was not specified.
	EntryKindUnspecified EntryKind = iota
	// EntryKindFolder indicates a browsable remote folder container.
	EntryKindFolder
	// EntryKindInspectionFile indicates an importable .khi inspection archive.
	EntryKindInspectionFile
)

const (
	// ConflictPolicyFail fails the upload with ErrAlreadyExists when a file with the same name exists.
	ConflictPolicyFail ConflictPolicy = iota
	// ConflictPolicyOverwrite replaces an existing remote file with the same name.
	ConflictPolicyOverwrite
	// ConflictPolicyRename saves the upload under a disambiguated non-conflicting name.
	ConflictPolicyRename
)

// EntryKind classifies a remote storage entry as a folder or inspection archive.
type EntryKind int

// ConflictPolicy controls how uploads handle an existing file with the same name.
type ConflictPolicy int

// Capabilities advertises which operations the configured remote storage provider supports.
type Capabilities struct {
	// CanList reports whether the provider supports listing remote entries.
	CanList bool
	// CanImport reports whether the provider supports downloading .khi archives into KHI.
	CanImport bool
	// CanSave reports whether the provider supports uploading local .khi archives.
	CanSave bool
	// SupportsFolders reports whether the provider organizes entries in hierarchical folders.
	SupportsFolders bool
	// SupportsOverwrite reports whether the provider supports overwriting existing files on save.
	SupportsOverwrite bool
	// SupportsURILookup reports whether the provider can resolve an entry directly from a URI.
	SupportsURILookup bool
}

// ParameterSpec describes a provider-specific request parameter surfaced to clients.
type ParameterSpec struct {
	// Key is the machine-readable key used in request parameter maps.
	Key string
	// Label is the human-readable label displayed in client UIs.
	Label string
	// Description explains how the parameter affects remote storage requests.
	Description string
	// Placeholder provides example input text for client forms.
	Placeholder string
	// Required reports whether callers must supply a non-empty value.
	Required bool
	// DefaultValue specifies the pre-populated default value when none is provided.
	DefaultValue string
}

// ProviderInfo describes the active remote storage backend and its supported features.
type ProviderInfo struct {
	// DisplayName is the human-readable name of the active remote storage backend.
	DisplayName string
	// Description summarizes the active remote storage backend.
	Description string
	// Icon is an optional URI or relative asset path to the icon image representing the backend.
	Icon string
	// Capabilities lists the feature flags supported by the provider.
	Capabilities Capabilities
	// ParameterSpecs declares optional or required backend-specific request parameters.
	ParameterSpecs []ParameterSpec
}

// Entry represents a folder or .khi inspection archive stored in remote storage.
type Entry struct {
	// ID is the backend-specific unique identifier of the entry.
	ID string
	// Name is the display filename or folder name.
	Name string
	// Kind indicates whether the entry is a folder or an inspection file.
	Kind EntryKind
	// SizeBytes is the size of the file in bytes, or zero for folders or unknown sizes.
	SizeBytes int64
	// ModifiedTime is the last modification timestamp, or zero when unavailable.
	ModifiedTime time.Time
	// WebURL is an optional browser-openable URL pointing to the entry.
	WebURL string
	// ParentFolderID is the identifier of the immediate parent folder, if known.
	ParentFolderID string
}

// Breadcrumb represents one folder segment in a navigation path from root to current folder.
type Breadcrumb struct {
	// FolderID is the backend-specific identifier of the folder segment.
	FolderID string
	// Name is the display name of the folder segment.
	Name string
}

// ListRequest specifies filtering, pagination, and provider parameters for listing remote entries.
type ListRequest struct {
	// FolderID selects the folder to list; empty targets the configured root folder.
	FolderID string
	// Query filters returned entries using a provider-supported search expression.
	Query string
	// PageToken resumes pagination from a previous ListResult.
	PageToken string
	// PageSize requests the maximum number of entries to return in one page.
	PageSize int
	// Parameters carries provider-specific request parameters keyed by ParameterSpec.Key.
	Parameters map[string]string
}

// ListResult holds one page of remote entries together with folder navigation metadata.
type ListResult struct {
	// CurrentFolderID is the identifier of the listed folder.
	CurrentFolderID string
	// CurrentFolderName is the display name of the listed folder.
	CurrentFolderName string
	// CurrentFolderWebURL is an optional browser-openable URL for the listed folder.
	CurrentFolderWebURL string
	// RootFolderID is the identifier of the configured root folder.
	RootFolderID string
	// Breadcrumbs lists folder segments from the root folder to the current folder.
	Breadcrumbs []Breadcrumb
	// Entries contains the folders and .khi archives returned for this page.
	Entries []Entry
	// NextPageToken carries the pagination cursor for the next page, or empty when exhausted.
	NextPageToken string
}

// TransferProgress reports byte and percentage progress for an active import or save transfer.
type TransferProgress struct {
	// ProgressPercentage is the completion percentage from 0 to 100.
	ProgressPercentage float64
	// BytesTransferred is the number of bytes transferred so far.
	BytesTransferred int64
	// TotalBytes is the expected total byte size, or zero when unknown.
	TotalBytes int64
	// Message describes the current transfer stage for display.
	Message string
}

// ProgressFunc receives intermediate transfer progress updates and may return an error to abort the transfer.
type ProgressFunc func(TransferProgress) error

// DownloadRequest identifies a remote .khi file to download by entry ID or URI.
type DownloadRequest struct {
	// EntryID is the backend-specific entry identifier; mutually exclusive with URI.
	EntryID string
	// URI is the remote storage URI to resolve when SupportsURILookup is true; mutually exclusive with EntryID.
	URI string
	// Parameters carries provider-specific request parameters keyed by ParameterSpec.Key.
	Parameters map[string]string
}

// UploadRequest describes the target location, filename, size, and conflict policy for saving a .khi archive.
type UploadRequest struct {
	// FolderID identifies the target remote folder, or empty for the backend default folder.
	FolderID string
	// FileName is the validated .khi filename to create or overwrite.
	FileName string
	// TotalSizeBytes is the exact byte size of the archive streamed from src.
	TotalSizeBytes int64
	// ConflictPolicy specifies how to handle an existing file with the same name.
	ConflictPolicy ConflictPolicy
	// Parameters carries provider-specific request parameters keyed by ParameterSpec.Key.
	Parameters map[string]string
}

// UploadResult describes the remote entry created or updated by UploadEntry.
type UploadResult struct {
	// Entry contains the metadata of the saved remote entry.
	Entry Entry
	// Overwritten reports whether the upload replaced an existing remote file.
	Overwritten bool
}

// Provider defines the pluggable backend contract for listing, downloading, and uploading .khi archives.
type Provider interface {
	// Info returns static metadata and advertised capabilities of the provider.
	Info() ProviderInfo
	// ListEntries lists folders and .khi files under the requested remote location.
	ListEntries(ctx context.Context, req ListRequest) (*ListResult, error)
	// DownloadEntry streams the target .khi file into dest, optionally invoking onProgress, and returns source entry metadata.
	DownloadEntry(ctx context.Context, req DownloadRequest, dest io.Writer, onProgress ProgressFunc) (*Entry, error)
	// UploadEntry streams a .khi archive from src into remote storage, optionally invoking onProgress, and returns saved entry metadata.
	UploadEntry(ctx context.Context, req UploadRequest, src io.Reader, onProgress ProgressFunc) (*UploadResult, error)
}
