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

import "errors"

var (
	// ErrDisabled is returned when no remote storage provider is configured.
	ErrDisabled = errors.New("remote storage is disabled")
	// ErrNotFound is returned when a requested remote entry, transfer, or local inspection does not exist.
	ErrNotFound = errors.New("remote storage resource not found")
	// ErrPermissionDenied is returned when the caller lacks permission or the provider does not support the operation.
	ErrPermissionDenied = errors.New("remote storage permission denied")
	// ErrAlreadyExists is returned when saving a file that already exists under a fail conflict policy.
	ErrAlreadyExists = errors.New("remote storage entry already exists")
	// ErrOutOfScope is returned when a target folder, entry, or URI falls outside the configured storage scope.
	ErrOutOfScope = errors.New("remote storage target is out of scope")
	// ErrInvalidArgument is returned when request parameters or inspection preconditions are invalid.
	ErrInvalidArgument = errors.New("invalid remote storage argument")
	// ErrReadOnly is returned when a write operation is attempted against a read-only provider.
	ErrReadOnly = errors.New("remote storage provider is read-only")
	// ErrUnauthenticated is returned when remote storage authentication credentials are missing, expired, or invalid.
	ErrUnauthenticated = errors.New("remote storage authentication required")
	// ErrInvalidKHIFile is returned when a downloaded file is not a valid .khi archive.
	ErrInvalidKHIFile = errors.New("invalid KHI archive")
)
