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
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/server/remotestorage"
)

type stubConfinementClient struct {
	files   map[string]*DriveFile
	errs    map[string]error
	fetched []string
}

func (c *stubConfinementClient) GetFile(_ context.Context, fileID string) (*DriveFile, error) {
	c.fetched = append(c.fetched, fileID)
	if err, ok := c.errs[fileID]; ok {
		return nil, err
	}
	if file, ok := c.files[fileID]; ok {
		return file, nil
	}
	return nil, remotestorage.ErrNotFound
}

func (c *stubConfinementClient) ListFiles(_ context.Context, _ DriveListParams) (*DriveListResult, error) {
	return &DriveListResult{}, nil
}

func (c *stubConfinementClient) DownloadFile(_ context.Context, _ string) (io.ReadCloser, error) {
	return nil, nil
}

func (c *stubConfinementClient) CreateFile(_ context.Context, _ DriveUploadParams) (*DriveFile, error) {
	return nil, nil
}

func (c *stubConfinementClient) UpdateFile(_ context.Context, _ DriveUploadParams) (*DriveFile, error) {
	return nil, nil
}

type funcRootResolver struct {
	resolveFn func(ctx context.Context, params map[string]string) (*ResolvedRoot, error)
}

func (r funcRootResolver) ResolveRoot(ctx context.Context, params map[string]string) (*ResolvedRoot, error) {
	return r.resolveFn(ctx, params)
}

// TestStaticRootFolderResolver verifies StaticRootFolderResolver returns the trimmed folder ID and panics on blank input.
func TestStaticRootFolderResolver(t *testing.T) {
	resolver := NewStaticRootFolderResolver("  root-folder-1  ")

	got, err := resolver.ResolveRoot(context.Background(), map[string]string{"ignored": "value"})

	if err != nil {
		t.Fatalf("ResolveRoot() unexpected error: %v", err)
	}
	want := &ResolvedRoot{
		FolderID: "root-folder-1",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("ResolveRoot() mismatch (-want +got):\n%s", diff)
	}
}

// TestNewStaticRootFolderResolver_PanicsOnBlank verifies fail-fast panic when constructed with a blank folder ID.
func TestNewStaticRootFolderResolver_PanicsOnBlank(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("NewStaticRootFolderResolver() did not panic for blank folder ID")
		}
	}()

	got := NewStaticRootFolderResolver("   ")
	t.Fatalf("NewStaticRootFolderResolver() unexpectedly returned %+v", got)
}

// TestResolveConfinedRoot verifies lazy metadata resolution, resolver overrides, and root validation errors.
func TestResolveConfinedRoot(t *testing.T) {
	testCases := []struct {
		name     string
		resolver RootFolderResolver
		files    map[string]*DriveFile
		errs     map[string]error
		wantID   string
		wantName string
		wantURL  string
		wantErr  error
	}{
		// Resolves canonical folder ID, name, and web URL lazily from Drive metadata when resolver leaves metadata empty.
		{
			name:     "lazy lookup from Drive metadata",
			resolver: NewStaticRootFolderResolver("root-alias"),
			files: map[string]*DriveFile{
				"root-alias": {
					ID:          "canonical-root",
					Name:        "Shared Archives",
					MimeType:    driveFolderMimeType,
					WebViewLink: "https://drive.google.com/drive/folders/canonical-root",
				},
			},
			wantID:   "canonical-root",
			wantName: "Shared Archives",
			wantURL:  "https://drive.google.com/drive/folders/canonical-root",
		},
		// Preserves custom display name and web URL overrides supplied by a dynamic resolver.
		{
			name: "preserves resolver display overrides",
			resolver: funcRootResolver{
				resolveFn: func(_ context.Context, _ map[string]string) (*ResolvedRoot, error) {
					return &ResolvedRoot{
						FolderID: "root-1",
						Name:     "Custom Root",
						WebURL:   "https://drive.google.com/drive/folders/custom",
					}, nil
				},
			},
			files: map[string]*DriveFile{
				"root-1": {
					ID:          "root-1",
					Name:        "Drive Name",
					MimeType:    driveFolderMimeType,
					WebViewLink: "https://drive.google.com/drive/folders/root-1",
				},
			},
			wantID:   "root-1",
			wantName: "Custom Root",
			wantURL:  "https://drive.google.com/drive/folders/custom",
		},
		// Falls back to configured folder ID when Drive metadata omits ID and Name.
		{
			name:     "falls back to folder ID when Drive metadata omits ID and Name",
			resolver: NewStaticRootFolderResolver("root-fallback"),
			files: map[string]*DriveFile{
				"root-fallback": {
					MimeType: driveFolderMimeType,
				},
			},
			wantID:   "root-fallback",
			wantName: "root-fallback",
			wantURL:  "",
		},
		// Rejects nil resolved root with ErrInvalidArgument.
		{
			name: "nil resolved root rejected",
			resolver: funcRootResolver{
				resolveFn: func(_ context.Context, _ map[string]string) (*ResolvedRoot, error) {
					return nil, nil
				},
			},
			wantErr: remotestorage.ErrInvalidArgument,
		},
		// Propagates errors returned by RootFolderResolver.
		{
			name: "resolver error propagated",
			resolver: funcRootResolver{
				resolveFn: func(_ context.Context, _ map[string]string) (*ResolvedRoot, error) {
					return nil, remotestorage.ErrPermissionDenied
				},
			},
			wantErr: remotestorage.ErrPermissionDenied,
		},
		// Rejects reserved Drive root aliases such as "root" before contacting Drive API.
		{
			name:     "reserved root alias rejected",
			resolver: NewStaticRootFolderResolver("root"),
			wantErr:  remotestorage.ErrInvalidArgument,
		},
		// Rejects trashed root folder with ErrNotFound.
		{
			name:     "trashed root rejected",
			resolver: NewStaticRootFolderResolver("root-trashed"),
			files: map[string]*DriveFile{
				"root-trashed": {
					ID:       "root-trashed",
					Name:     "Old Root",
					MimeType: driveFolderMimeType,
					Trashed:  true,
				},
			},
			wantErr: remotestorage.ErrNotFound,
		},
		// Rejects non-folder Drive item configured as root with ErrInvalidArgument.
		{
			name:     "non-folder root rejected",
			resolver: NewStaticRootFolderResolver("file-as-root"),
			files: map[string]*DriveFile{
				"file-as-root": {
					ID:       "file-as-root",
					Name:     "cluster.khi",
					MimeType: defaultArchiveMimeType,
				},
			},
			wantErr: remotestorage.ErrInvalidArgument,
		},
		// Propagates Drive metadata fetch errors for root folder.
		{
			name:     "root fetch error propagated",
			resolver: NewStaticRootFolderResolver("missing-root"),
			errs: map[string]error{
				"missing-root": remotestorage.ErrNotFound,
			},
			wantErr: remotestorage.ErrNotFound,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			client := &stubConfinementClient{
				files: tc.files,
				errs:  tc.errs,
			}

			got, err := resolveConfinedRoot(context.Background(), client, tc.resolver, nil)

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("resolveConfinedRoot() error = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr != nil {
				return
			}
			if got.folderID != tc.wantID {
				t.Errorf("folderID = %q, want %q", got.folderID, tc.wantID)
			}
			if got.name != tc.wantName {
				t.Errorf("name = %q, want %q", got.name, tc.wantName)
			}
			if got.webURL != tc.wantURL {
				t.Errorf("webURL = %q, want %q", got.webURL, tc.wantURL)
			}
		})
	}
}

// TestResolveConfinedFolder verifies root, nested, multi-parent, out-of-root, cycle, depth-limit, trashed, and breadcrumb confinement.
func TestResolveConfinedFolder(t *testing.T) {
	rootMeta := &DriveFile{
		ID:       "root",
		Name:     "Root",
		MimeType: driveFolderMimeType,
		Parents:  []string{"above-root-secret"},
	}
	root := &confinedRoot{
		folderID: "root",
		name:     "Root",
		webURL:   "https://drive.google.com/drive/folders/root",
		meta:     rootMeta,
	}

	depth32Files, depth32Target := buildNestedFolderChain("root", 32)
	depth33Files, depth33Target := buildNestedFolderChain("root", 33)

	testCases := []struct {
		name            string
		folderID        string
		files           map[string]*DriveFile
		errs            map[string]error
		wantBreadcrumbs []remotestorage.Breadcrumb
		wantErr         error
		wantFetchCount  int
		forbidFetchID   string
	}{
		// Returns only the root breadcrumb when folderID is empty and never fetches ancestors above root.
		{
			name:     "empty folder ID targets root without leaking ancestors",
			folderID: "",
			wantBreadcrumbs: []remotestorage.Breadcrumb{
				{FolderID: "root", Name: "Root"},
			},
			forbidFetchID: "above-root-secret",
		},
		// Returns only the root breadcrumb when folderID explicitly matches root.
		{
			name:     "explicit root folder ID",
			folderID: "root",
			wantBreadcrumbs: []remotestorage.Breadcrumb{
				{FolderID: "root", Name: "Root"},
			},
			forbidFetchID: "above-root-secret",
		},
		// Builds breadcrumbs from [root, ..., current] for a deeply nested subfolder and falls back to ID when a folder name is empty.
		{
			name:     "nested subfolder builds ordered breadcrumbs from root",
			folderID: "sub-2",
			files: map[string]*DriveFile{
				"sub-1": {
					ID:       "sub-1",
					Name:     "",
					MimeType: driveFolderMimeType,
					Parents:  []string{"root"},
				},
				"sub-2": {
					ID:       "sub-2",
					Name:     "Cluster A",
					MimeType: driveFolderMimeType,
					Parents:  []string{"sub-1"},
				},
			},
			wantBreadcrumbs: []remotestorage.Breadcrumb{
				{FolderID: "root", Name: "Root"},
				{FolderID: "sub-1", Name: "sub-1"},
				{FolderID: "sub-2", Name: "Cluster A"},
			},
			forbidFetchID: "above-root-secret",
		},
		// Accepts a multi-parent folder when root is among its parents even if not first.
		{
			name:     "multi-parent folder matching root",
			folderID: "multi",
			files: map[string]*DriveFile{
				"multi": {
					ID:       "multi",
					Name:     "Shared Sub",
					MimeType: driveFolderMimeType,
					Parents:  []string{"other-parent", "root"},
				},
			},
			wantBreadcrumbs: []remotestorage.Breadcrumb{
				{FolderID: "root", Name: "Root"},
				{FolderID: "multi", Name: "Shared Sub"},
			},
		},
		// Accepts a folder located exactly at the 32-hop maximum confinement depth.
		{
			name:     "nested folder at exact max depth succeeds",
			folderID: depth32Target,
			files:    depth32Files,
		},
		// Rejects a folder exceeding the 32-hop maximum confinement depth with ErrOutOfScope.
		{
			name:     "nested folder exceeding max depth rejected",
			folderID: depth33Target,
			files:    depth33Files,
			wantErr:  remotestorage.ErrOutOfScope,
		},
		// Rejects a folder whose ancestor chain terminates without reaching root.
		{
			name:     "out-of-root folder rejected",
			folderID: "outside-child",
			files: map[string]*DriveFile{
				"outside-child": {
					ID:       "outside-child",
					Name:     "Outside Child",
					MimeType: driveFolderMimeType,
					Parents:  []string{"outside-root"},
				},
				"outside-root": {
					ID:       "outside-root",
					Name:     "Outside Root",
					MimeType: driveFolderMimeType,
					Parents:  []string{""},
				},
			},
			wantErr: remotestorage.ErrOutOfScope,
		},
		// Rejects an indirect parent cycle (child -> cycle-a -> cycle-b -> cycle-a) immediately upon revisiting cycle-a.
		{
			name:     "cycle in parent hierarchy rejected",
			folderID: "cycle-child",
			files: map[string]*DriveFile{
				"cycle-child": {
					ID:       "cycle-child",
					Name:     "Cycle Child",
					MimeType: driveFolderMimeType,
					Parents:  []string{"cycle-a"},
				},
				"cycle-a": {
					ID:       "cycle-a",
					Name:     "Cycle A",
					MimeType: driveFolderMimeType,
					Parents:  []string{"cycle-b"},
				},
				"cycle-b": {
					ID:       "cycle-b",
					Name:     "Cycle B",
					MimeType: driveFolderMimeType,
					Parents:  []string{"cycle-a"},
				},
			},
			wantErr:        remotestorage.ErrOutOfScope,
			wantFetchCount: 3,
		},
		// Rejects a trashed target folder with ErrNotFound.
		{
			name:     "trashed target folder rejected",
			folderID: "trashed-sub",
			files: map[string]*DriveFile{
				"trashed-sub": {
					ID:       "trashed-sub",
					Name:     "Trashed",
					MimeType: driveFolderMimeType,
					Parents:  []string{"root"},
					Trashed:  true,
				},
			},
			wantErr: remotestorage.ErrNotFound,
		},
		// Rejects a folder whose intermediate ancestor is trashed with ErrOutOfScope.
		{
			name:     "trashed intermediate ancestor rejected",
			folderID: "child-of-trashed",
			files: map[string]*DriveFile{
				"child-of-trashed": {
					ID:       "child-of-trashed",
					Name:     "Child",
					MimeType: driveFolderMimeType,
					Parents:  []string{"trashed-parent"},
				},
				"trashed-parent": {
					ID:       "trashed-parent",
					Name:     "Trashed Parent",
					MimeType: driveFolderMimeType,
					Parents:  []string{"root"},
					Trashed:  true,
				},
			},
			wantErr: remotestorage.ErrOutOfScope,
		},
		// Rejects a non-folder target ID with ErrInvalidArgument.
		{
			name:     "non-folder target rejected",
			folderID: "file-1",
			files: map[string]*DriveFile{
				"file-1": {
					ID:       "file-1",
					Name:     "cluster.khi",
					MimeType: defaultArchiveMimeType,
					Parents:  []string{"root"},
				},
			},
			wantErr: remotestorage.ErrInvalidArgument,
		},
		// Propagates target GetFile errors directly.
		{
			name:     "missing target folder returns ErrNotFound",
			folderID: "does-not-exist",
			wantErr:  remotestorage.ErrNotFound,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			client := &stubConfinementClient{
				files: tc.files,
				errs:  tc.errs,
			}

			_, gotBreadcrumbs, err := resolveConfinedFolder(context.Background(), client, root, tc.folderID)

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("resolveConfinedFolder() error = %v, want %v", err, tc.wantErr)
			}
			if tc.wantBreadcrumbs != nil {
				if diff := cmp.Diff(tc.wantBreadcrumbs, gotBreadcrumbs); diff != "" {
					t.Errorf("breadcrumbs mismatch (-want +got):\n%s", diff)
				}
			}
			if tc.wantFetchCount > 0 && len(client.fetched) != tc.wantFetchCount {
				t.Errorf("GetFile fetch count = %d (%v), want %d", len(client.fetched), client.fetched, tc.wantFetchCount)
			}
			if tc.forbidFetchID != "" {
				for _, id := range client.fetched {
					if id == tc.forbidFetchID {
						t.Errorf("confinement unexpectedly fetched ancestor %q above root", tc.forbidFetchID)
					}
				}
			}
		})
	}
}

// TestResolveConfinedFolder_ParentLookupErrors verifies missing/forbidden parent mapping to ErrOutOfScope vs propagating auth errors.
func TestResolveConfinedFolder_ParentLookupErrors(t *testing.T) {
	root := &confinedRoot{
		folderID: "root",
		name:     "Root",
	}
	vectors := []struct {
		parentErr error
		wantErr   error
	}{
		{parentErr: remotestorage.ErrNotFound, wantErr: remotestorage.ErrOutOfScope},
		{parentErr: remotestorage.ErrPermissionDenied, wantErr: remotestorage.ErrOutOfScope},
		{parentErr: remotestorage.ErrUnauthenticated, wantErr: remotestorage.ErrUnauthenticated},
	}

	for _, vec := range vectors {
		client := &stubConfinementClient{
			files: map[string]*DriveFile{
				"child": {
					ID:       "child",
					Name:     "Child",
					MimeType: driveFolderMimeType,
					Parents:  []string{"parent"},
				},
			},
			errs: map[string]error{
				"parent": vec.parentErr,
			},
		}

		_, _, err := resolveConfinedFolder(context.Background(), client, root, "child")

		if !errors.Is(err, vec.wantErr) {
			t.Errorf("resolveConfinedFolder(parentErr=%v) error = %v, want %v", vec.parentErr, err, vec.wantErr)
		}
	}
}

// TestVerifyEntryConfinement verifies entry confinement for root identity, descendants, and out-of-scope entries.
func TestVerifyEntryConfinement(t *testing.T) {
	root := &confinedRoot{
		folderID: "root",
		name:     "Root",
	}

	testCases := []struct {
		name    string
		target  *DriveFile
		files   map[string]*DriveFile
		wantErr error
	}{
		// Accepts target equal to root without parent lookups.
		{
			name: "target equals root",
			target: &DriveFile{
				ID: "root",
			},
		},
		// Accepts file nested beneath root.
		{
			name: "file nested under root",
			target: &DriveFile{
				ID:      "file-1",
				Parents: []string{"sub-1"},
			},
			files: map[string]*DriveFile{
				"sub-1": {
					ID:       "sub-1",
					MimeType: driveFolderMimeType,
					Parents:  []string{"root"},
				},
			},
		},
		// Rejects file outside root with ErrOutOfScope.
		{
			name: "file outside root",
			target: &DriveFile{
				ID:      "file-outside",
				Parents: []string{"other"},
			},
			files: map[string]*DriveFile{
				"other": {
					ID:       "other",
					MimeType: driveFolderMimeType,
				},
			},
			wantErr: remotestorage.ErrOutOfScope,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			client := &stubConfinementClient{
				files: tc.files,
			}

			err := verifyEntryConfinement(context.Background(), client, root, tc.target)

			if !errors.Is(err, tc.wantErr) {
				t.Errorf("verifyEntryConfinement() error = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func buildNestedFolderChain(rootID string, depth int) (map[string]*DriveFile, string) {
	files := make(map[string]*DriveFile, depth)
	parentID := rootID
	for i := 1; i <= depth; i++ {
		id := fmt.Sprintf("depth-%d", i)
		files[id] = &DriveFile{
			ID:       id,
			Name:     id,
			MimeType: driveFolderMimeType,
			Parents:  []string{parentID},
		}
		parentID = id
	}
	return files, parentID
}
