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
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/pkg/server/mcp/scene"
)

// TestEmbedContext_PrefetchBatchesOncePerInspection verifies prefetch deduplicates log IDs, skips out-of-scope inspections, skips cold loads for RefScene, and avoids reloading missing prefetched IDs.
func TestEmbedContext_PrefetchBatchesOncePerInspection(t *testing.T) {
	loader := newTestLogLoader(t, map[string][]testLogSpec{
		"insp-a": {
			{
				summary:  "first log",
				yamlBody: `insertId: "id-1"`,
			},
		},
		"insp-b": {
			{
				summary:  "scene log",
				yamlBody: `insertId: "id-b1"`,
			},
		},
		"insp-out": {
			{
				summary:  "out of scope",
				yamlBody: `insertId: "id-out"`,
			},
		},
	})
	store := scene.NewStore(time.Hour)
	sceneOnly := issueTestScene(t, store, "insp-a", &scene.Overlay{
		Markers: []scene.ResolvedMarker{
			{
				ID:    "m1",
				Badge: "E1",
				LogID: 1,
			},
		},
	})
	sceneWithLogs := issueTestScene(t, store, "insp-b", &scene.Overlay{
		Markers: []scene.ResolvedMarker{
			{
				ID:    "m2",
				Badge: "E2",
				LogID: 1,
			},
		},
	})
	ectx := NewEmbedContext([]string{
		"insp-b",
		"insp-a",
		"insp-a",
	}, loader, store)
	defer func() {
		if closeErr := ectx.Close(); closeErr != nil {
			t.Errorf("Close() unexpected error: %v", closeErr)
		}
	}()
	ctx := context.Background()

	err := ectx.prefetch(ctx, []EmbedRef{
		{
			Kind:         RefLog,
			InspectionID: "insp-a",
			LogID:        1,
		},
		{
			Kind:         RefLogMeta,
			InspectionID: "insp-a",
			LogID:        99,
		},
		{
			Kind:         RefLog,
			InspectionID: "insp-a",
			LogID:        1,
		},
		{
			Kind:         RefLog,
			InspectionID: "insp-out",
			LogID:        1,
		},
		{
			Kind:    RefScene,
			SceneID: sceneOnly.SceneID,
		},
		{
			Kind:    RefSceneWithLogs,
			SceneID: sceneWithLogs.SceneID,
		},
	})

	if err != nil {
		t.Fatalf("prefetch() unexpected error: %v", err)
	}
	wantIDs := []string{
		"insp-b",
		"insp-a",
	}
	if diff := cmp.Diff(wantIDs, ectx.InspectionIDs()); diff != "" {
		t.Errorf("InspectionIDs() mismatch (-want +got):\n%s", diff)
	}
	if _, found, lookupErr := ectx.Log(ctx, "insp-a", 1); lookupErr != nil || !found {
		t.Errorf("Log(insp-a, 1) = (_, %v, %v), want found=true, err=nil", found, lookupErr)
	}
	if _, found, lookupErr := ectx.Log(ctx, "insp-a", 99); lookupErr != nil || found {
		t.Errorf("Log(insp-a, 99) = (_, %v, %v), want found=false, err=nil", found, lookupErr)
	}
	if _, found, lookupErr := ectx.LogQueryMetadata(ctx, "insp-a", 99); lookupErr != nil || found {
		t.Errorf("LogQueryMetadata(insp-a, 99) = (_, %v, %v), want found=false, err=nil", found, lookupErr)
	}
	wantCalls := []loadCall{
		{
			inspectionID: "insp-a",
			logIDs: []uint32{
				1,
				99,
			},
		},
		{
			inspectionID: "insp-b",
			logIDs: []uint32{
				1,
			},
		},
	}
	if diff := cmp.Diff(wantCalls, loader.calls, cmp.AllowUnexported(loadCall{})); diff != "" {
		t.Errorf("LoadLogs calls mismatch (-want +got):\n%s", diff)
	}
}

// TestEmbedContext_RefSceneSkipsColdLogLoad verifies prefetching a plain RefScene does not trigger LoadLogs.
func TestEmbedContext_RefSceneSkipsColdLogLoad(t *testing.T) {
	loader := newTestLogLoader(t, map[string][]testLogSpec{
		"insp-a": {
			{
				summary:  "unused",
				yamlBody: `insertId: "id-1"`,
			},
		},
	})
	store := scene.NewStore(time.Hour)
	stored := issueTestScene(t, store, "insp-a", &scene.Overlay{
		Markers: []scene.ResolvedMarker{
			{
				ID:       "m1",
				Badge:    "E1",
				LogID:    1,
				InsertID: "id-1",
			},
		},
	})
	ectx := NewEmbedContext([]string{
		"insp-a",
	}, loader, store)

	err := ectx.prefetch(context.Background(), []EmbedRef{
		{
			Kind:    RefScene,
			SceneID: stored.SceneID,
		},
	})

	if err != nil {
		t.Fatalf("prefetch() unexpected error: %v", err)
	}
	if len(loader.calls) != 0 {
		t.Errorf("len(LoadLogs calls) = %d, want 0", len(loader.calls))
	}
}

// TestEmbedContext_LazyLoadAndClose verifies an unprefetched log is fetched lazily and memoized until Close clears the cache.
func TestEmbedContext_LazyLoadAndClose(t *testing.T) {
	loader := newTestLogLoader(t, map[string][]testLogSpec{
		"insp-a": {
			{
				summary:  "lazy summary",
				yamlBody: `insertId: "id-1"`,
			},
		},
	})
	ectx := NewEmbedContext([]string{
		"insp-a",
	}, loader, scene.NewStore(time.Hour))
	ctx := context.Background()

	first, firstFound, firstErr := ectx.Log(ctx, "insp-a", 1)
	second, secondFound, secondErr := ectx.Log(ctx, "insp-a", 1)
	closeErr := ectx.Close()

	if firstErr != nil || secondErr != nil || closeErr != nil {
		t.Fatalf("unexpected errors: first=%v second=%v close=%v", firstErr, secondErr, closeErr)
	}
	if !firstFound || !secondFound {
		t.Fatalf("expected both lookups found, got first=%v second=%v", firstFound, secondFound)
	}
	if first.Summary != "lazy summary" || second.Summary != "lazy summary" {
		t.Errorf("summary = (%q, %q), want \"lazy summary\"", first.Summary, second.Summary)
	}
	if len(loader.calls) != 1 {
		t.Errorf("len(LoadLogs calls) = %d, want 1", len(loader.calls))
	}
	if len(ectx.sources) != 0 || len(ectx.lazySources) != 0 || len(ectx.logs) != 0 {
		t.Errorf("Close() left cached entries: sources=%d lazySources=%d logs=%d", len(ectx.sources), len(ectx.lazySources), len(ectx.logs))
	}
}

// TestEmbedContext_LazyLoadAfterPrefetchAndLogSummary verifies lazy loading a second log after prefetch works without losing the first and logSummary reuses cached logs.
func TestEmbedContext_LazyLoadAfterPrefetchAndLogSummary(t *testing.T) {
	loader := newTestLogLoader(t, map[string][]testLogSpec{
		"insp-a": {
			{
				summary:  "first summary",
				yamlBody: `insertId: "id-1"`,
			},
			{
				summary:  "second summary",
				yamlBody: `insertId: "id-2"`,
			},
		},
	})
	ectx := NewEmbedContext([]string{
		"insp-a",
	}, loader, scene.NewStore(time.Hour))
	ctx := context.Background()
	if err := ectx.prefetch(ctx, []EmbedRef{
		{
			Kind:         RefLog,
			InspectionID: "insp-a",
			LogID:        1,
		},
	}); err != nil {
		t.Fatalf("prefetch() unexpected error: %v", err)
	}

	if _, found, err := ectx.Log(ctx, "insp-a", 1); err != nil || !found {
		t.Fatalf("Log(1) = (%v, %v), want found", found, err)
	}
	cachedSum, err1 := ectx.logSummary(ctx, "insp-a", 1)
	lazySum, err2 := ectx.logSummary(ctx, "insp-a", 2)
	missingSum, err3 := ectx.logSummary(ctx, "insp-a", 99)

	if err1 != nil || err2 != nil || err3 != nil {
		t.Fatalf("logSummary() unexpected errors: %v / %v / %v", err1, err2, err3)
	}
	if cachedSum != "first summary" {
		t.Errorf("cachedSum = %q, want \"first summary\"", cachedSum)
	}
	if lazySum != "second summary" {
		t.Errorf("lazySum = %q, want \"second summary\"", lazySum)
	}
	if missingSum != "" {
		t.Errorf("missingSum = %q, want empty", missingSum)
	}
	if len(loader.calls) != 3 {
		t.Errorf("len(LoadLogs calls) = %d, want 3", len(loader.calls))
	}
}

// TestEmbedContext_SceneCachesErrors verifies Scene returns and caches ErrUnknownScene and ErrExpiredScene.
func TestEmbedContext_SceneCachesErrors(t *testing.T) {
	loader := newTestLogLoader(t, nil)
	expiredStore := scene.NewStore(0)
	expired := issueTestScene(t, expiredStore, "insp-a", nil)
	ectx := NewEmbedContext([]string{
		"insp-a",
	}, loader, expiredStore)

	_, firstExpiredErr := ectx.Scene(expired.SceneID)
	_, secondExpiredErr := ectx.Scene(expired.SceneID)
	_, missingErr := ectx.Scene("scn_missing")

	if !errors.Is(firstExpiredErr, scene.ErrExpiredScene) {
		t.Errorf("first expired Scene() err = %v, want ErrExpiredScene", firstExpiredErr)
	}
	if !errors.Is(secondExpiredErr, scene.ErrExpiredScene) {
		t.Errorf("cached expired Scene() err = %v, want ErrExpiredScene", secondExpiredErr)
	}
	if !errors.Is(missingErr, scene.ErrUnknownScene) {
		t.Errorf("missing Scene() err = %v, want ErrUnknownScene", missingErr)
	}
	if len(ectx.scenes) != 2 {
		t.Errorf("len(ectx.scenes) = %d, want 2", len(ectx.scenes))
	}
	if !errors.Is(ectx.scenes[expired.SceneID].err, scene.ErrExpiredScene) {
		t.Errorf("cached scenes[%q].err = %v, want ErrExpiredScene", expired.SceneID, ectx.scenes[expired.SceneID].err)
	}
	if !errors.Is(ectx.scenes["scn_missing"].err, scene.ErrUnknownScene) {
		t.Errorf("cached scenes[%q].err = %v, want ErrUnknownScene", "scn_missing", ectx.scenes["scn_missing"].err)
	}
}

// TestEmbedContext_LazySourceSharedAcrossMetadataAndLog verifies a lazily fetched log after prefetch remains available to Log after LogQueryMetadata without reloading, and Close releases it.
func TestEmbedContext_LazySourceSharedAcrossMetadataAndLog(t *testing.T) {
	loader := newTestLogLoader(t, map[string][]testLogSpec{
		"insp-a": {
			{
				summary:  "prefetched",
				yamlBody: `insertId: "id-1"`,
			},
			{
				summary:  "lazy second",
				yamlBody: `insertId: "id-2"`,
			},
		},
	})
	ectx := NewEmbedContext([]string{
		"insp-a",
	}, loader, scene.NewStore(time.Hour))
	ctx := context.Background()
	if err := ectx.prefetch(ctx, []EmbedRef{
		{
			Kind:         RefLog,
			InspectionID: "insp-a",
			LogID:        1,
		},
	}); err != nil {
		t.Fatalf("prefetch() unexpected error: %v", err)
	}

	meta, metaFound, metaErr := ectx.LogQueryMetadata(ctx, "insp-a", 2)
	detail, logFound, logErr := ectx.Log(ctx, "insp-a", 2)
	_, missMetaFound, missMetaErr := ectx.LogQueryMetadata(ctx, "insp-a", 99)
	_, missLogFound, missLogErr := ectx.Log(ctx, "insp-a", 99)
	lazyCountBeforeClose := len(ectx.lazySources)
	closeErr := ectx.Close()

	if metaErr != nil {
		t.Fatalf("LogQueryMetadata(2) unexpected error: %v", metaErr)
	}
	if logErr != nil {
		t.Fatalf("Log(2) unexpected error: %v", logErr)
	}
	if missMetaErr != nil {
		t.Fatalf("LogQueryMetadata(99) unexpected error: %v", missMetaErr)
	}
	if missLogErr != nil {
		t.Fatalf("Log(99) unexpected error: %v", missLogErr)
	}
	if closeErr != nil {
		t.Fatalf("Close() unexpected error: %v", closeErr)
	}
	if !metaFound {
		t.Errorf("LogQueryMetadata(2) found = false, want true")
	}
	if meta.InsertID != "id-2" {
		t.Errorf("LogQueryMetadata(2).InsertID = %q, want \"id-2\"", meta.InsertID)
	}
	if !logFound {
		t.Fatalf("Log(2) found = false, want true")
	}
	if detail.Summary != "lazy second" {
		t.Errorf("Log(2).Summary = %q, want \"lazy second\"", detail.Summary)
	}
	if missMetaFound {
		t.Errorf("LogQueryMetadata(99) found = true, want false")
	}
	if missLogFound {
		t.Errorf("Log(99) found = true, want false")
	}
	if lazyCountBeforeClose != 1 {
		t.Errorf("len(lazySources) before Close = %d, want 1", lazyCountBeforeClose)
	}
	if len(ectx.lazySources) != 0 {
		t.Errorf("len(lazySources) after Close = %d, want 0", len(ectx.lazySources))
	}
	if len(loader.calls) != 3 {
		t.Errorf("len(LoadLogs calls) = %d, want 3", len(loader.calls))
	}
}

// TestEmbedContext_PrefetchSkipsAlreadyAttempted verifies a second prefetch skips log IDs already loaded or attempted for the inspection.
func TestEmbedContext_PrefetchSkipsAlreadyAttempted(t *testing.T) {
	loader := newTestLogLoader(t, map[string][]testLogSpec{
		"insp-a": {
			{
				summary:  "one",
				yamlBody: `insertId: "id-1"`,
			},
		},
	})
	ectx := NewEmbedContext([]string{
		"insp-a",
	}, loader, scene.NewStore(time.Hour))
	refs := []EmbedRef{
		{
			Kind:         RefLog,
			InspectionID: "insp-a",
			LogID:        1,
		},
	}

	firstErr := ectx.prefetch(context.Background(), refs)
	secondErr := ectx.prefetch(context.Background(), refs)

	if firstErr != nil {
		t.Fatalf("first prefetch() unexpected error: %v", firstErr)
	}
	if secondErr != nil {
		t.Fatalf("second prefetch() unexpected error: %v", secondErr)
	}
	if len(loader.calls) != 1 {
		t.Errorf("len(LoadLogs calls) = %d, want 1", len(loader.calls))
	}
}
