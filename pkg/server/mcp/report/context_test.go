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

// TestEmbedContext_LoadAndClose verifies InspectionIDs deduplication, on-demand log loading, memoization, and Close cleanup.
func TestEmbedContext_LoadAndClose(t *testing.T) {
	loader := newTestLogLoader(t, map[string][]testLogSpec{
		"insp-a": {
			{
				summary:  "lazy summary",
				yamlBody: `insertId: "id-1"`,
			},
		},
	})
	ectx := NewEmbedContext([]string{
		"insp-b",
		"insp-a",
		"insp-a",
	}, loader, scene.NewStore(time.Hour))
	ctx := context.Background()

	first, firstFound, firstErr := ectx.Log(ctx, "insp-a", 1)
	second, secondFound, secondErr := ectx.Log(ctx, "insp-a", 1)
	closeErr := ectx.Close()

	if firstErr != nil || secondErr != nil || closeErr != nil {
		t.Fatalf("unexpected errors: first=%v second=%v close=%v", firstErr, secondErr, closeErr)
	}
	wantIDs := []string{
		"insp-b",
		"insp-a",
	}
	if diff := cmp.Diff(wantIDs, ectx.InspectionIDs()); diff != "" {
		t.Errorf("InspectionIDs() mismatch (-want +got):\n%s", diff)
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
	if len(ectx.sources) != 0 || len(ectx.logs) != 0 {
		t.Errorf("Close() left cached entries: sources=%d logs=%d", len(ectx.sources), len(ectx.logs))
	}
}

// TestEmbedContext_LogSummary verifies logSummary reuses cached logs, loads uncached logs, and returns empty for missing IDs.
func TestEmbedContext_LogSummary(t *testing.T) {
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

// TestEmbedContext_SourceSharedAcrossMetadataAndLog verifies a loaded log source is shared across LogQueryMetadata and Log without reloading, including missing IDs, and Close releases it.
func TestEmbedContext_SourceSharedAcrossMetadataAndLog(t *testing.T) {
	loader := newTestLogLoader(t, map[string][]testLogSpec{
		"insp-a": {
			{
				summary:  "first",
				yamlBody: `insertId: "id-1"`,
			},
			{
				summary:  "second",
				yamlBody: `insertId: "id-2"`,
			},
		},
	})
	ectx := NewEmbedContext([]string{
		"insp-a",
	}, loader, scene.NewStore(time.Hour))
	ctx := context.Background()

	meta, metaFound, metaErr := ectx.LogQueryMetadata(ctx, "insp-a", 2)
	detail, logFound, logErr := ectx.Log(ctx, "insp-a", 2)
	_, missMetaFound, missMetaErr := ectx.LogQueryMetadata(ctx, "insp-a", 99)
	_, missLogFound, missLogErr := ectx.Log(ctx, "insp-a", 99)
	sourcesBeforeClose := len(ectx.sources)
	closeErr := ectx.Close()

	if err := errors.Join(metaErr, logErr, missMetaErr, missLogErr, closeErr); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	type sourceShareResult struct {
		metaFound          bool
		metaInsertID       string
		logFound           bool
		logSummary         string
		missMetaFound      bool
		missLogFound       bool
		sourcesBeforeClose int
		sourcesAfterClose  int
		loadCalls          int
	}
	got := sourceShareResult{
		metaFound:          metaFound,
		metaInsertID:       meta.InsertID,
		logFound:           logFound,
		missMetaFound:      missMetaFound,
		missLogFound:       missLogFound,
		sourcesBeforeClose: sourcesBeforeClose,
		sourcesAfterClose:  len(ectx.sources),
		loadCalls:          len(loader.calls),
	}
	if detail != nil {
		got.logSummary = detail.Summary
	}
	want := sourceShareResult{
		metaFound:          true,
		metaInsertID:       "id-2",
		logFound:           true,
		logSummary:         "second",
		sourcesBeforeClose: 2,
		loadCalls:          2,
	}
	if diff := cmp.Diff(want, got, cmp.AllowUnexported(sourceShareResult{})); diff != "" {
		t.Errorf("EmbedContext source sharing mismatch (-want +got):\n%s", diff)
	}
}
