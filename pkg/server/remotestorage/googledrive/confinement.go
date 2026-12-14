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
	"slices"
	"strings"

	"github.com/GoogleCloudPlatform/khi/pkg/parameters"
	"github.com/GoogleCloudPlatform/khi/pkg/server/remotestorage"
)

const maxConfinementDepth = 32

var _ RootFolderResolver = (*StaticRootFolderResolver)(nil)

// ResolvedRoot describes the Google Drive root folder confining a remote storage request.
type ResolvedRoot struct {
	// FolderID is the Google Drive folder ID acting as the confinement root.
	FolderID string
	// Name is an optional display name override for the root folder; when empty, Provider looks it up from Drive metadata.
	Name string
	// WebURL is an optional browser-openable URL override for the root folder; when empty, Provider looks it up from Drive metadata.
	WebURL string
}

// RootFolderResolver resolves the confining Google Drive root folder for each request.
// Downstream extensions may implement this interface to derive dynamic roots from request parameters.
type RootFolderResolver interface {
	// ResolveRoot returns the confining root folder for params.
	ResolveRoot(ctx context.Context, params map[string]string) (*ResolvedRoot, error)
}

// StaticRootFolderResolver always resolves to a single configured Google Drive folder ID.
type StaticRootFolderResolver struct {
	folderID string
}

type confinedRoot struct {
	folderID string
	name     string
	webURL   string
	meta     *DriveFile
}

// NewStaticRootFolderResolver constructs a StaticRootFolderResolver for folderID.
func NewStaticRootFolderResolver(folderID string) *StaticRootFolderResolver {
	trimmed := strings.TrimSpace(folderID)
	if trimmed == "" {
		panic("folderID is required")
	}
	return &StaticRootFolderResolver{
		folderID: trimmed,
	}
}

// ResolveRoot returns the configured folder ID with empty metadata so Provider resolves Name and WebURL lazily from Drive.
func (r *StaticRootFolderResolver) ResolveRoot(_ context.Context, _ map[string]string) (*ResolvedRoot, error) {
	return &ResolvedRoot{
		FolderID: r.folderID,
	}, nil
}

// resolveConfinedRoot resolves the request's root folder and loads its canonical Drive metadata.
func resolveConfinedRoot(
	ctx context.Context,
	client DriveClient,
	resolver RootFolderResolver,
	params map[string]string,
) (*confinedRoot, error) {
	resolved, err := resolver.ResolveRoot(ctx, params)
	if err != nil {
		return nil, err
	}
	if resolved == nil || strings.TrimSpace(resolved.FolderID) == "" {
		return nil, fmt.Errorf("%w: resolved Google Drive root folder ID is empty", remotestorage.ErrInvalidArgument)
	}

	rootID := strings.TrimSpace(resolved.FolderID)
	if parameters.IsReservedGoogleDriveFolderAlias(rootID) {
		return nil, fmt.Errorf("%w: Google Drive root folder ID %q is a reserved Drive alias; specify a concrete folder ID", remotestorage.ErrInvalidArgument, rootID)
	}
	meta, err := client.GetFile(ctx, rootID)
	if err != nil {
		return nil, err
	}
	if meta.Trashed {
		return nil, fmt.Errorf("%w: configured Google Drive root folder %q is trashed", remotestorage.ErrNotFound, rootID)
	}
	if meta.MimeType != driveFolderMimeType {
		return nil, fmt.Errorf("%w: configured Google Drive root %q is not a folder", remotestorage.ErrInvalidArgument, rootID)
	}

	canonicalID := meta.ID
	if canonicalID == "" {
		canonicalID = rootID
	}
	name := strings.TrimSpace(resolved.Name)
	if name == "" {
		name = meta.Name
	}
	if name == "" {
		name = canonicalID
	}
	webURL := strings.TrimSpace(resolved.WebURL)
	if webURL == "" {
		webURL = meta.WebViewLink
	}
	return &confinedRoot{
		folderID: canonicalID,
		name:     name,
		webURL:   webURL,
		meta:     meta,
	}, nil
}

// resolveConfinedFolder fetches folderID (or root when folderID is empty), verifies it is a non-trashed folder
// equal to or descended from root, and returns the folder metadata along with breadcrumbs from [root, ..., folder].
func resolveConfinedFolder(
	ctx context.Context,
	client DriveClient,
	root *confinedRoot,
	folderID string,
) (*DriveFile, []remotestorage.Breadcrumb, error) {
	targetID := strings.TrimSpace(folderID)
	if targetID == "" || targetID == root.folderID {
		return root.meta, []remotestorage.Breadcrumb{
			{
				FolderID: root.folderID,
				Name:     root.name,
			},
		}, nil
	}

	target, err := client.GetFile(ctx, targetID)
	if err != nil {
		return nil, nil, err
	}
	if target.Trashed {
		return nil, nil, fmt.Errorf("%w: Google Drive folder %q is trashed", remotestorage.ErrNotFound, target.ID)
	}
	if target.MimeType != driveFolderMimeType {
		return nil, nil, fmt.Errorf("%w: Google Drive entry %q is not a folder", remotestorage.ErrInvalidArgument, target.ID)
	}

	chain, err := walkAncestorsToRoot(ctx, client, root.folderID, target)
	if err != nil {
		return nil, nil, err
	}
	return target, buildBreadcrumbs(root, chain), nil
}

// verifyEntryConfinement verifies that target is equal to or descended from root.
func verifyEntryConfinement(ctx context.Context, client DriveClient, root *confinedRoot, target *DriveFile) error {
	if target.ID == root.folderID {
		return nil
	}
	_, err := walkAncestorsToRoot(ctx, client, root.folderID, target)
	return err
}

// walkAncestorsToRoot walks parent pointers upward from target until reaching rootFolderID.
// It returns the visited chain [target, parent, ...] excluding rootFolderID, enforcing cycle detection and maxConfinementDepth.
func walkAncestorsToRoot(
	ctx context.Context,
	client DriveClient,
	rootFolderID string,
	target *DriveFile,
) ([]*DriveFile, error) {
	visited := map[string]struct{}{
		target.ID: {},
	}
	chain := []*DriveFile{target}
	current := target

	for range maxConfinementDepth {
		if slices.Contains(current.Parents, rootFolderID) {
			return chain, nil
		}
		parentID := firstNonEmptyParent(current.Parents)
		if parentID == "" {
			return nil, fmt.Errorf("%w: Google Drive item %q is outside root folder %q", remotestorage.ErrOutOfScope, target.ID, rootFolderID)
		}
		if _, seen := visited[parentID]; seen {
			return nil, fmt.Errorf("%w: cycle detected in parent hierarchy for Google Drive item %q", remotestorage.ErrOutOfScope, target.ID)
		}
		visited[parentID] = struct{}{}

		parent, err := fetchConfinedParent(ctx, client, parentID)
		if err != nil {
			return nil, err
		}
		chain = append(chain, parent)
		current = parent
	}

	return nil, fmt.Errorf("%w: ancestor depth limit (%d) exceeded for Google Drive item %q", remotestorage.ErrOutOfScope, maxConfinementDepth, target.ID)
}

func fetchConfinedParent(ctx context.Context, client DriveClient, parentID string) (*DriveFile, error) {
	parent, err := client.GetFile(ctx, parentID)
	if err != nil {
		if errors.Is(err, remotestorage.ErrNotFound) || errors.Is(err, remotestorage.ErrPermissionDenied) {
			return nil, fmt.Errorf("%w: parent folder %q is inaccessible", remotestorage.ErrOutOfScope, parentID)
		}
		return nil, err
	}
	if parent.Trashed {
		return nil, fmt.Errorf("%w: ancestor folder %q is trashed", remotestorage.ErrOutOfScope, parentID)
	}
	return parent, nil
}

func firstNonEmptyParent(parents []string) string {
	for _, parentID := range parents {
		if trimmed := strings.TrimSpace(parentID); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func buildBreadcrumbs(root *confinedRoot, chain []*DriveFile) []remotestorage.Breadcrumb {
	breadcrumbs := make([]remotestorage.Breadcrumb, 0, len(chain)+1)
	breadcrumbs = append(breadcrumbs, remotestorage.Breadcrumb{
		FolderID: root.folderID,
		Name:     root.name,
	})
	for i := len(chain) - 1; i >= 0; i-- {
		node := chain[i]
		name := node.Name
		if name == "" {
			name = node.ID
		}
		breadcrumbs = append(breadcrumbs, remotestorage.Breadcrumb{
			FolderID: node.ID,
			Name:     name,
		})
	}
	return breadcrumbs
}
