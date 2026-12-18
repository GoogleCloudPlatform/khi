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

package scene

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/mdtemplate"
	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
)

const (
	// DefaultTTL defines how long an issued timeline scene remains accessible in memory.
	DefaultTTL = 24 * time.Hour

	defaultMaxSceneEntries = 512
)

var (
	// ErrUnknownScene indicates that a scene ID was never issued or has already been evicted.
	ErrUnknownScene = errors.New("unknown scene ID")
	// ErrExpiredScene indicates that a scene ID was accessed after its TTL elapsed.
	ErrExpiredScene = errors.New("scene has expired")
)

// Stored represents an immutable timeline scene stored in Store.
type Stored struct {
	// SceneID is the unique identifier assigned to the stored scene.
	SceneID string
	// ParentSceneID is the parent scene ID from which this scene was derived, if any.
	ParentSceneID string
	// ExpiresAt is the UTC timestamp after which the scene expires.
	ExpiresAt time.Time
	// Spec holds the canonical scene specification used for child inheritance and patching.
	Spec Spec
	// Document holds the resolved JSON scene payload served over HTTP.
	Document Document
}

// Store stores immutable timeline scene definitions in memory with a TTL and LRU eviction limit, and serves them over HTTP.
type Store struct {
	ttl        time.Duration
	maxEntries int
	now        func() time.Time

	mu          sync.Mutex
	nextSeq     uint64
	entriesByID map[string]*sceneEntry
}

type sceneEntry struct {
	stored        Stored
	jsonData      []byte
	lastAccessSeq uint64
}

type errorResponse struct {
	Error string `json:"error"`
}

// NewStore creates an in-memory Store that retains issued scenes for ttl, evicting the least-recently-used entry once full.
func NewStore(ttl time.Duration) *Store {
	return &Store{
		ttl:         ttl,
		maxEntries:  defaultMaxSceneEntries,
		now:         time.Now,
		entriesByID: make(map[string]*sceneEntry),
	}
}

// Issue stores a new immutable scene derived from optional parentSceneID and returns its Stored record.
func (s *Store) Issue(parentSceneID string, spec Spec, doc Document) (Stored, error) {
	now := s.now().UTC()
	expiresAt := now.Add(s.ttl)
	sceneID := "scn_" + strings.ToLower(rand.Text()[:16])

	doc.SceneID = sceneID
	doc.ParentSceneID = parentSceneID
	doc.ExpiresAt = expiresAt

	jsonData, err := json.Marshal(doc)
	if err != nil {
		return Stored{}, fmt.Errorf("failed to marshal timeline scene document: %w", err)
	}

	stored := Stored{
		SceneID:       sceneID,
		ParentSceneID: parentSceneID,
		ExpiresAt:     expiresAt,
		Spec:          spec,
		Document:      doc,
	}

	s.mu.Lock()
	// Sweeping expired entries on issue bounds memory growth without a background goroutine.
	s.sweepExpiredLocked(now)
	for len(s.entriesByID) >= s.maxEntries {
		s.evictOldestLocked()
	}
	s.nextSeq++
	s.entriesByID[sceneID] = &sceneEntry{
		stored:        stored,
		jsonData:      jsonData,
		lastAccessSeq: s.nextSeq,
	}
	s.mu.Unlock()

	return stored, nil
}

// Get retrieves an unexpired Stored scene by sceneID.
func (s *Store) Get(sceneID string) (Stored, error) {
	entry, err := s.lookup(sceneID)
	if err != nil {
		return Stored{}, err
	}
	return entry.stored, nil
}

// MergePatch resolves parentSceneID when set and merges patch overrides and annotations into a new immutable Spec.
func (s *Store) MergePatch(ctx context.Context, parentSceneID string, patch Spec) (Spec, *mcpsdk.CallToolResult) {
	if parentSceneID == "" {
		if patch.Annotations != nil {
			if errRes := applyClearLayers(ctx, &Annotations{}, patch.Annotations.ClearLayers); errRes != nil {
				return Spec{}, errRes
			}
		}
		merged := patch.Clone()
		if merged.Annotations != nil {
			merged.Annotations.ClearLayers = nil
			merged.Annotations.RemoveIDs = nil
			if isAnnotationsEmpty(merged.Annotations) {
				merged.Annotations = nil
			}
		}
		return merged, nil
	}

	parent, errRes := s.resolveParentScene(ctx, parentSceneID, patch.InspectionID)
	if errRes != nil {
		return Spec{}, errRes
	}

	merged := parent.Spec.Clone()
	merged.Filter = mergeFilters(merged.Filter, patch.Filter)
	if len(patch.TimelineIDs) > 0 {
		merged.TimelineIDs = slices.Clone(patch.TimelineIDs)
	}
	if patch.MaxDepth > 0 {
		merged.MaxDepth = patch.MaxDepth
	}
	if patch.MaxNodes > 0 {
		merged.MaxNodes = patch.MaxNodes
	}
	if patch.TimezoneShiftHours != 0 {
		merged.TimezoneShiftHours = patch.TimezoneShiftHours
	}

	if patch.Annotations != nil {
		var errRes *mcpsdk.CallToolResult
		merged.Annotations, errRes = mergeAnnotations(ctx, merged.Annotations, patch.Annotations)
		if errRes != nil {
			return Spec{}, errRes
		}
	}

	return merged, nil
}

// ServeScene serves the JSON scene document for sceneID over HTTP GET or HEAD.
func (s *Store) ServeScene(w http.ResponseWriter, r *http.Request, sceneID string) {
	entry, err := s.lookup(sceneID)
	if err != nil {
		status := http.StatusNotFound
		if errors.Is(err, ErrExpiredScene) {
			status = http.StatusGone
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(status)
		if r.Method == http.MethodHead {
			return
		}
		if encodeErr := json.NewEncoder(w).Encode(errorResponse{Error: err.Error()}); encodeErr != nil {
			slog.WarnContext(r.Context(), "failed to write MCP scene error response", "error", encodeErr)
		}
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(entry.jsonData)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	if _, err := w.Write(entry.jsonData); err != nil {
		slog.WarnContext(r.Context(), "failed to write MCP scene response", "error", err)
	}
}

func (s *Store) resolveParentScene(ctx context.Context, parentSceneID, inspectionID string) (Stored, *mcpsdk.CallToolResult) {
	parent, err := s.Get(parentSceneID)
	if err != nil {
		if errors.Is(err, ErrExpiredScene) {
			res, _, _ := mdtemplate.ErrorResult(
				ctx,
				"SCENE_EXPIRED",
				fmt.Sprintf("Parent scene `%s` has expired.", parentSceneID),
				"Create a new scene by specifying `inspectionId` and `filter`.",
			)
			return Stored{}, res
		}
		res, _, _ := mdtemplate.ErrorResult(
			ctx,
			"SCENE_NOT_FOUND",
			fmt.Sprintf("No scene with ID `%s` exists.", parentSceneID),
			"Create a new scene by specifying `inspectionId` and `filter`.",
		)
		return Stored{}, res
	}
	if inspectionID != "" && inspectionID != parent.Spec.InspectionID {
		res, _, _ := mdtemplate.ErrorResult(
			ctx,
			"INVALID_ARGUMENT",
			fmt.Sprintf("inspectionId `%s` does not match parentSceneId `%s` (`%s`).", inspectionID, parentSceneID, parent.Spec.InspectionID),
			"Omit `inspectionId` when patching a parent scene, or omit `parentSceneId` to create a new scene.",
		)
		return Stored{}, res
	}
	return parent, nil
}

func (s *Store) lookup(sceneID string) (sceneEntry, error) {
	if sceneID == "" {
		return sceneEntry{}, ErrUnknownScene
	}
	now := s.now().UTC()

	s.mu.Lock()
	defer s.mu.Unlock()
	entry, found := s.entriesByID[sceneID]
	if !found {
		return sceneEntry{}, ErrUnknownScene
	}
	if !now.Before(entry.stored.ExpiresAt) {
		delete(s.entriesByID, sceneID)
		return sceneEntry{}, ErrExpiredScene
	}
	s.nextSeq++
	entry.lastAccessSeq = s.nextSeq
	return *entry, nil
}

func (s *Store) sweepExpiredLocked(now time.Time) {
	for id, entry := range s.entriesByID {
		if !now.Before(entry.stored.ExpiresAt) {
			delete(s.entriesByID, id)
		}
	}
}

// evictOldestLocked removes the least-recently-used entry.
// Callers must hold s.mu and ensure s.entriesByID is non-empty.
func (s *Store) evictOldestLocked() {
	var victim *sceneEntry
	for _, entry := range s.entriesByID {
		if victim == nil || entry.lastAccessSeq < victim.lastAccessSeq {
			victim = entry
		}
	}
	delete(s.entriesByID, victim.stored.SceneID)
}

func applyClearLayers(ctx context.Context, out *Annotations, layers []AnnotationLayer) *mcpsdk.CallToolResult {
	for _, layer := range layers {
		switch layer {
		case AnnotationLayerAll:
			*out = Annotations{}
		case AnnotationLayerPalette:
			out.Palette = nil
		case AnnotationLayerMarkers:
			out.Markers = nil
		case AnnotationLayerSpans:
			out.Spans = nil
		case AnnotationLayerRowHighlights:
			out.RowHighlights = nil
		case AnnotationLayerDiffExcerpts:
			out.DiffExcerpts = nil
		case AnnotationLayerManifestExcerpts:
			out.ManifestExcerpts = nil
		case AnnotationLayerLogExcerpts:
			out.LogExcerpts = nil
		case AnnotationLayerConnectors:
			out.Connectors = nil
		case AnnotationLayerCallouts:
			out.Callouts = nil
		default:
			res, _, _ := mdtemplate.ErrorResult(
				ctx,
				"INVALID_ARGUMENT",
				fmt.Sprintf("Unknown annotation layer `%s` in `annotations.clearLayers`.", layer),
				"Supported layers: `palette`, `markers`, `spans`, `rowHighlights`, `diffExcerpts`, `manifestExcerpts`, `logExcerpts`, `connectors`, `callouts`, `all`.",
			)
			return res
		}
	}
	return nil
}

func mergeFilters(base, override workbench.Filter) workbench.Filter {
	out := cloneFilter(base)
	if override.TimelineQuery != "" {
		out.TimelineQuery = override.TimelineQuery
	}
	if override.TimelineExclusionQuery != "" {
		out.TimelineExclusionQuery = override.TimelineExclusionQuery
	}
	if override.LogQuery != "" {
		out.LogQuery = override.LogQuery
	}
	if override.StartTime != nil {
		t := override.StartTime.UTC()
		out.StartTime = &t
	}
	if override.EndTime != nil {
		t := override.EndTime.UTC()
		out.EndTime = &t
	}
	if override.ExcludeTimelinesWithoutLogs != nil {
		v := *override.ExcludeTimelinesWithoutLogs
		out.ExcludeTimelinesWithoutLogs = &v
	}
	return out
}

func deleteNilIfEmpty[T any](s []T, del func(T) bool) []T {
	s = slices.DeleteFunc(s, del)
	if len(s) == 0 {
		return nil
	}
	return s
}

func mergeAnnotations(ctx context.Context, base, patch *Annotations) (*Annotations, *mcpsdk.CallToolResult) {
	var out Annotations
	if base != nil {
		out = *base
	}
	if errRes := applyClearLayers(ctx, &out, patch.ClearLayers); errRes != nil {
		return nil, errRes
	}
	removeAnnotationsByID(&out, patch.RemoveIDs)
	appendMergedAnnotations(&out, patch)
	out.ClearLayers = nil
	out.RemoveIDs = nil

	if isAnnotationsEmpty(&out) {
		return nil, nil
	}
	return &out, nil
}

func removeAnnotationsByID(out *Annotations, removeIDs []string) {
	if len(removeIDs) == 0 {
		return
	}
	removeSet := make(map[string]bool, len(removeIDs))
	for _, id := range removeIDs {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			removeSet[trimmed] = true
		}
	}
	out.Palette = deleteNilIfEmpty(out.Palette, func(pe PaletteEntry) bool {
		return removeSet[strings.TrimSpace(pe.ID)]
	})
	out.Markers = deleteNilIfEmpty(out.Markers, func(m MarkerAnnotation) bool {
		return removeSet[m.Badge] || removeSet[m.Label]
	})
	out.Spans = deleteNilIfEmpty(out.Spans, func(sp SpanAnnotation) bool {
		return removeSet[sp.Label]
	})
	out.RowHighlights = deleteNilIfEmpty(out.RowHighlights, func(rh RowHighlight) bool {
		return removeSet[rh.RoleLabel]
	})
	out.DiffExcerpts = deleteNilIfEmpty(out.DiffExcerpts, func(de DiffExcerpt) bool {
		return removeSet[de.Badge]
	})
	out.ManifestExcerpts = deleteNilIfEmpty(out.ManifestExcerpts, func(me ManifestExcerpt) bool {
		return removeSet[me.Badge]
	})
	out.LogExcerpts = deleteNilIfEmpty(out.LogExcerpts, func(le LogExcerpt) bool {
		return removeSet[le.Badge]
	})
	out.Connectors = deleteNilIfEmpty(out.Connectors, func(c ConnectorAnnotation) bool {
		return removeSet[c.Badge] || removeSet[c.Label]
	})
	out.Callouts = deleteNilIfEmpty(out.Callouts, func(ca CalloutAnnotation) bool {
		return removeSet[ca.Label]
	})
}

func appendMergedAnnotations(out, patch *Annotations) {
	if patch.DimUnlistedRows != nil {
		v := *patch.DimUnlistedRows
		out.DimUnlistedRows = &v
	}
	patchCopy := cloneAnnotations(patch)
	for _, pe := range patchCopy.Palette {
		pe.ID = strings.TrimSpace(pe.ID)
		idx := slices.IndexFunc(out.Palette, func(existing PaletteEntry) bool {
			return strings.TrimSpace(existing.ID) == pe.ID
		})
		if idx >= 0 {
			out.Palette[idx] = pe
		} else {
			out.Palette = append(out.Palette, pe)
		}
	}
	out.Markers = append(out.Markers, patchCopy.Markers...)
	out.Spans = append(out.Spans, patchCopy.Spans...)
	out.RowHighlights = append(out.RowHighlights, patchCopy.RowHighlights...)
	out.DiffExcerpts = append(out.DiffExcerpts, patchCopy.DiffExcerpts...)
	out.ManifestExcerpts = append(out.ManifestExcerpts, patchCopy.ManifestExcerpts...)
	out.LogExcerpts = append(out.LogExcerpts, patchCopy.LogExcerpts...)
	out.Connectors = append(out.Connectors, patchCopy.Connectors...)
	out.Callouts = append(out.Callouts, patchCopy.Callouts...)
}
