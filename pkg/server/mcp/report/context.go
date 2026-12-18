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

package report

import (
	"context"
	"errors"
	"maps"
	"slices"

	"github.com/RoaringBitmap/roaring/v2"

	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/scene"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
)

// LogLoader loads a LogSource holding the requested 1-based log IDs for an inspection.
type LogLoader interface {
	// LoadLogs returns a LogSource containing the requested log IDs for inspectionID, omitting absent IDs.
	LoadLogs(ctx context.Context, inspectionID string, logIDs *roaring.Bitmap) (*workbench.LogSource, error)
}

// EmbedContext caches prefetched and lazily loaded logs, metadata, and scenes for a single report request.
type EmbedContext struct {
	inspectionIDs []string
	allowed       map[string]struct{}
	logLoader     LogLoader
	sceneStore    *scene.Store
	sources       map[string]*cachedLogSource
	lazySources   map[logCacheKey]*workbench.LogSource
	logs          map[logCacheKey]cachedRawLog
	meta          map[logCacheKey]cachedLogMeta
	scenes        map[string]cachedScene
}

type logCacheKey struct {
	inspectionID string
	logID        uint32
}

type cachedLogSource struct {
	source    *workbench.LogSource
	attempted *roaring.Bitmap
}

type cachedRawLog struct {
	detail *workbench.RawLogDetail
	found  bool
}

type cachedLogMeta struct {
	meta  workbench.LogQueryMetadata
	found bool
}

type cachedScene struct {
	stored scene.Stored
	err    error
}

// NewEmbedContext creates a request-scoped EmbedContext scoped to inspectionIDs.
// logLoader and sceneStore must be non-nil.
func NewEmbedContext(inspectionIDs []string, logLoader LogLoader, sceneStore *scene.Store) *EmbedContext {
	if logLoader == nil {
		panic("report: NewEmbedContext requires a non-nil LogLoader")
	}
	if sceneStore == nil {
		panic("report: NewEmbedContext requires a non-nil scene.Store")
	}
	allowed := make(map[string]struct{}, len(inspectionIDs))
	deduped := make([]string, 0, len(inspectionIDs))
	for _, id := range inspectionIDs {
		if _, seen := allowed[id]; seen {
			continue
		}
		allowed[id] = struct{}{}
		deduped = append(deduped, id)
	}
	return &EmbedContext{
		inspectionIDs: deduped,
		allowed:       allowed,
		logLoader:     logLoader,
		sceneStore:    sceneStore,
		sources:       make(map[string]*cachedLogSource),
		lazySources:   make(map[logCacheKey]*workbench.LogSource),
		logs:          make(map[logCacheKey]cachedRawLog),
		meta:          make(map[logCacheKey]cachedLogMeta),
		scenes:        make(map[string]cachedScene),
	}
}

// InspectionIDs returns a copy of the deduplicated inspection IDs in scope for this request.
func (c *EmbedContext) InspectionIDs() []string {
	return slices.Clone(c.inspectionIDs)
}

// HasInspection reports whether id is in scope for this request.
func (c *EmbedContext) HasInspection(id string) bool {
	_, ok := c.allowed[id]
	return ok
}

// Log returns the memoized raw log detail for (inspectionID, logID), reporting found=false when the log does not exist.
func (c *EmbedContext) Log(ctx context.Context, inspectionID string, logID uint32) (*workbench.RawLogDetail, bool, error) {
	key := logCacheKey{
		inspectionID: inspectionID,
		logID:        logID,
	}
	if cached, ok := c.logs[key]; ok {
		return cached.detail, cached.found, nil
	}
	src, err := c.sourceForLog(ctx, inspectionID, logID)
	if err != nil {
		return nil, false, err
	}
	detail, err := src.RawLogDetail(logID)
	if errors.Is(err, workbench.ErrLogNotFound) {
		c.logs[key] = cachedRawLog{
			found: false,
		}
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	c.logs[key] = cachedRawLog{
		detail: detail,
		found:  true,
	}
	return detail, true, nil
}

// LogQueryMetadata returns the memoized zero-YAML query metadata for (inspectionID, logID), reporting found=false when absent.
func (c *EmbedContext) LogQueryMetadata(ctx context.Context, inspectionID string, logID uint32) (workbench.LogQueryMetadata, bool, error) {
	key := logCacheKey{
		inspectionID: inspectionID,
		logID:        logID,
	}
	if cached, ok := c.meta[key]; ok {
		return cached.meta, cached.found, nil
	}
	src, err := c.sourceForLog(ctx, inspectionID, logID)
	if err != nil {
		return workbench.LogQueryMetadata{}, false, err
	}
	meta, found := src.LogQueryMetadata(logID)
	c.meta[key] = cachedLogMeta{
		meta:  meta,
		found: found,
	}
	return meta, found, nil
}

// Scene returns the memoized stored scene for sceneID or its lookup error (such as scene.ErrExpiredScene or scene.ErrUnknownScene).
func (c *EmbedContext) Scene(sceneID string) (scene.Stored, error) {
	if cached, ok := c.scenes[sceneID]; ok {
		return cached.stored, cached.err
	}
	stored, err := c.sceneStore.Get(sceneID)
	c.scenes[sceneID] = cachedScene{
		stored: stored,
		err:    err,
	}
	return stored, err
}

// Close releases all cached log sources, metadata entries, and scene snapshots held by this context.
func (c *EmbedContext) Close() error {
	clear(c.sources)
	clear(c.lazySources)
	clear(c.logs)
	clear(c.meta)
	clear(c.scenes)
	return nil
}

func (c *EmbedContext) logSummary(ctx context.Context, inspectionID string, logID uint32) (string, error) {
	key := logCacheKey{
		inspectionID: inspectionID,
		logID:        logID,
	}
	if cached, ok := c.logs[key]; ok && cached.found {
		return cached.detail.Summary, nil
	}
	src, err := c.sourceForLog(ctx, inspectionID, logID)
	if err != nil {
		return "", err
	}
	entry := src.LookupLog(logID)
	if entry == nil || entry.ID == 0 || src.InternPool == nil {
		return "", nil
	}
	return src.InternPool.ResolveStringFromID(entry.SummaryStringID), nil
}

func (c *EmbedContext) prefetch(ctx context.Context, refs []EmbedRef) error {
	bitmapsByInspection := make(map[string]*roaring.Bitmap)
	for _, ref := range refs {
		switch ref.Kind {
		case RefScene, RefSceneWithLogs:
			c.collectScenePrefetchRefs(bitmapsByInspection, ref)
		case RefLog, RefLogMeta:
			c.addPrefetchLogRef(bitmapsByInspection, ref.InspectionID, ref.LogID)
		}
	}

	for _, inspectionID := range slices.Sorted(maps.Keys(bitmapsByInspection)) {
		bm := bitmapsByInspection[inspectionID]
		src, err := c.logLoader.LoadLogs(ctx, inspectionID, bm)
		if err != nil {
			return err
		}
		c.sources[inspectionID] = &cachedLogSource{
			source:    src,
			attempted: bm.Clone(),
		}
	}
	return nil
}

func (c *EmbedContext) collectScenePrefetchRefs(bitmapsByInspection map[string]*roaring.Bitmap, ref EmbedRef) {
	stored, err := c.Scene(ref.SceneID)
	if err != nil || ref.Kind != RefSceneWithLogs || !c.HasInspection(stored.Document.InspectionID) {
		return
	}
	for _, row := range scene.BuildResolvedEvidenceRows(stored.Document.Overlay) {
		c.addPrefetchLogRef(bitmapsByInspection, stored.Document.InspectionID, row.LogID)
	}
}

func (c *EmbedContext) addPrefetchLogRef(bitmapsByInspection map[string]*roaring.Bitmap, inspectionID string, logID uint32) {
	if logID == 0 || !c.HasInspection(inspectionID) {
		return
	}
	if entry, ok := c.sources[inspectionID]; ok && (entry.attempted.Contains(logID) || entry.source.LookupLog(logID) != nil) {
		return
	}
	bm, ok := bitmapsByInspection[inspectionID]
	if !ok {
		bm = roaring.New()
		bitmapsByInspection[inspectionID] = bm
	}
	bm.Add(logID)
}

func (c *EmbedContext) sourceForLog(ctx context.Context, inspectionID string, logID uint32) (*workbench.LogSource, error) {
	key := logCacheKey{
		inspectionID: inspectionID,
		logID:        logID,
	}
	if src, ok := c.lazySources[key]; ok {
		return src, nil
	}
	if entry, ok := c.sources[inspectionID]; ok {
		if entry.source.LookupLog(logID) != nil || entry.attempted.Contains(logID) {
			return entry.source, nil
		}
	}
	bm := roaring.BitmapOf(logID)
	src, err := c.logLoader.LoadLogs(ctx, inspectionID, bm)
	if err != nil {
		return nil, err
	}
	if entry, ok := c.sources[inspectionID]; ok {
		// Retain lazily fetched sources per log without discarding an earlier prefetched batch source.
		entry.attempted.Add(logID)
		if src.LookupLog(logID) != nil {
			c.lazySources[key] = src
		}
		return src, nil
	}
	c.sources[inspectionID] = &cachedLogSource{
		source:    src,
		attempted: bm,
	}
	return src, nil
}
