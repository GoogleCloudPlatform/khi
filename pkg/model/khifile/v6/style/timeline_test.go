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

package style

import (
	"encoding/json"
	"math"
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/testing/protocmp"

	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
)

// TestRegisterTimelineType verifies sequential 1-based ID assignment and chunk inclusion for registered timeline types.
func TestRegisterTimelineType(t *testing.T) {
	reset()
	t.Cleanup(reset)
	want1 := &pb.TimelineType{
		Id:           proto.Uint32(1),
		Label:        proto.String("Type 1"),
		Description:  proto.String("Desc 1"),
		Icon:         proto.String("icon-1"),
		Height:       proto.Float32(1.0),
		Visible:      proto.Bool(true),
		SortPriority: proto.Int32(1),
		BackgroundColor: &pb.HDRColor4{
			R: proto.Float32(1), G: proto.Float32(1), B: proto.Float32(1), A: proto.Float32(1),
		},
		ForegroundColor: &pb.HDRColor4{
			R: proto.Float32(0), G: proto.Float32(0), B: proto.Float32(0), A: proto.Float32(1),
		},
		TypeChipBackgroundColor: &pb.HDRColor4{
			R: proto.Float32(0.5), G: proto.Float32(0.5), B: proto.Float32(0.5), A: proto.Float32(1),
		},
		TypeChipForegroundColor: &pb.HDRColor4{
			R: proto.Float32(0), G: proto.Float32(0), B: proto.Float32(0), A: proto.Float32(1),
		},
	}
	want2 := &pb.TimelineType{
		Id:           proto.Uint32(2),
		Label:        proto.String("Type 2"),
		Description:  proto.String("Desc 2"),
		Icon:         proto.String("icon-2"),
		Height:       proto.Float32(1.0),
		Visible:      proto.Bool(true),
		SortPriority: proto.Int32(2),
		BackgroundColor: &pb.HDRColor4{
			R: proto.Float32(1), G: proto.Float32(1), B: proto.Float32(1), A: proto.Float32(1),
		},
		ForegroundColor: &pb.HDRColor4{
			R: proto.Float32(0), G: proto.Float32(0), B: proto.Float32(0), A: proto.Float32(1),
		},
		TypeChipBackgroundColor: &pb.HDRColor4{
			R: proto.Float32(0.5), G: proto.Float32(0.5), B: proto.Float32(0.5), A: proto.Float32(1),
		},
		TypeChipForegroundColor: &pb.HDRColor4{
			R: proto.Float32(0), G: proto.Float32(0), B: proto.Float32(0), A: proto.Float32(1),
		},
	}

	got1 := MustRegisterTimelineType("Type 1", "Desc 1", "icon-1", 1.0, Color{1, 1, 1, 1}, Color{0, 0, 0, 1}, Color{0.5, 0.5, 0.5, 1}, Color{0, 0, 0, 1}, true, 1, nil)
	got2 := MustRegisterTimelineType("Type 2", "Desc 2", "icon-2", 1.0, Color{1, 1, 1, 1}, Color{0, 0, 0, 1}, Color{0.5, 0.5, 0.5, 1}, Color{0, 0, 0, 1}, true, 2, nil)
	chunk := GenerateChunk()

	if diff := cmp.Diff(want1, got1, protocmp.Transform()); diff != "" {
		t.Errorf("first MustRegisterTimelineType() mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(want2, got2, protocmp.Transform()); diff != "" {
		t.Errorf("second MustRegisterTimelineType() mismatch (-want +got):\n%s", diff)
	}
	if len(chunk.TimelineTypes) != 2 {
		t.Fatalf("expected 2 TimelineTypes in chunk, got %d", len(chunk.TimelineTypes))
	}
	if diff := cmp.Diff([]*pb.TimelineType{want1, want2}, chunk.TimelineTypes, protocmp.Transform()); diff != "" {
		t.Errorf("chunk.TimelineTypes mismatch (-want +got):\n%s", diff)
	}
}

// TestRegisterConcurrent verifies thread-safe sequential 1-based verb ID allocation under concurrent registration.
func TestRegisterConcurrent(t *testing.T) {
	reset()
	t.Cleanup(reset)

	const numGoroutines = 100
	var wg sync.WaitGroup
	var readyWg sync.WaitGroup
	start := make(chan struct{})
	wg.Add(numGoroutines)
	readyWg.Add(numGoroutines)

	for range numGoroutines {
		go func() {
			defer wg.Done()
			readyWg.Done()
			<-start
			MustRegisterVerb("Concurrent Verb", Color{1, 1, 1, 1}, Color{0, 0, 0, 1}, true)
		}()
	}

	readyWg.Wait()
	close(start)
	wg.Wait()
	chunk := GenerateChunk()

	if len(chunk.Verbs) != numGoroutines {
		t.Fatalf("expected %d Verbs registered, got %d", numGoroutines, len(chunk.Verbs))
	}

	// Verify all IDs from 1 to numGoroutines exist exactly once.
	idMap := make(map[uint32]bool, numGoroutines)
	for _, verb := range chunk.Verbs {
		if verb.Id == nil {
			t.Fatalf("verb ID is nil")
		}
		if *verb.Id < 1 || *verb.Id > numGoroutines {
			t.Errorf("verb ID = %d, want in [1, %d]", *verb.Id, numGoroutines)
		}
		if idMap[*verb.Id] {
			t.Errorf("duplicate ID found: %d", *verb.Id)
		}
		idMap[*verb.Id] = true
	}

	if len(idMap) != numGoroutines {
		t.Errorf("expected %d unique IDs, got %d", numGoroutines, len(idMap))
	}
}

// TestGenerateChunkHasAllSlices verifies GenerateChunk returns all five registered style slices with complete fields.
func TestGenerateChunkHasAllSlices(t *testing.T) {
	reset()
	t.Cleanup(reset)
	wantSeverities := []*pb.Severity{
		{
			Id:         proto.Uint32(1),
			Label:      proto.String("Sev"),
			ShortLabel: proto.String("S"),
			Order:      proto.Int32(1),
			BackgroundColor: &pb.HDRColor4{
				R: proto.Float32(1), G: proto.Float32(1), B: proto.Float32(1), A: proto.Float32(1),
			},
			ForegroundColor: &pb.HDRColor4{
				R: proto.Float32(0), G: proto.Float32(0), B: proto.Float32(0), A: proto.Float32(1),
			},
		},
	}
	wantVerbs := []*pb.Verb{
		{
			Id:      proto.Uint32(1),
			Label:   proto.String("Verb"),
			Visible: proto.Bool(true),
			BackgroundColor: &pb.HDRColor4{
				R: proto.Float32(1), G: proto.Float32(1), B: proto.Float32(1), A: proto.Float32(1),
			},
			ForegroundColor: &pb.HDRColor4{
				R: proto.Float32(0), G: proto.Float32(0), B: proto.Float32(0), A: proto.Float32(1),
			},
		},
	}
	wantLogTypes := []*pb.LogType{
		{
			Id:          proto.Uint32(1),
			Label:       proto.String("Log"),
			Description: proto.String("Desc"),
			BackgroundColor: &pb.HDRColor4{
				R: proto.Float32(1), G: proto.Float32(1), B: proto.Float32(1), A: proto.Float32(1),
			},
			ForegroundColor: &pb.HDRColor4{
				R: proto.Float32(0), G: proto.Float32(0), B: proto.Float32(0), A: proto.Float32(1),
			},
		},
	}
	wantRevisionStates := []*pb.RevisionState{
		{
			Id:          proto.Uint32(1),
			Label:       proto.String("RevState"),
			Icon:        proto.String("icon"),
			Description: proto.String("Desc"),
			Style:       pb.RevisionStateStyle_REVISION_STATE_STYLE_NORMAL.Enum(),
			BackgroundColor: &pb.HDRColor4{
				R: proto.Float32(1), G: proto.Float32(1), B: proto.Float32(1), A: proto.Float32(1),
			},
		},
	}
	wantTimelineTypes := []*pb.TimelineType{
		{
			Id:           proto.Uint32(1),
			Label:        proto.String("Timeline"),
			Description:  proto.String("Desc"),
			Icon:         proto.String("icon"),
			Height:       proto.Float32(1.0),
			Visible:      proto.Bool(true),
			SortPriority: proto.Int32(1),
			BackgroundColor: &pb.HDRColor4{
				R: proto.Float32(1), G: proto.Float32(1), B: proto.Float32(1), A: proto.Float32(1),
			},
			ForegroundColor: &pb.HDRColor4{
				R: proto.Float32(0), G: proto.Float32(0), B: proto.Float32(0), A: proto.Float32(1),
			},
			TypeChipBackgroundColor: &pb.HDRColor4{
				R: proto.Float32(0.5), G: proto.Float32(0.5), B: proto.Float32(0.5), A: proto.Float32(1),
			},
			TypeChipForegroundColor: &pb.HDRColor4{
				R: proto.Float32(0), G: proto.Float32(0), B: proto.Float32(0), A: proto.Float32(1),
			},
		},
	}
	MustRegisterSeverity("Sev", "S", Color{1, 1, 1, 1}, Color{0, 0, 0, 1}, 1)
	MustRegisterVerb("Verb", Color{1, 1, 1, 1}, Color{0, 0, 0, 1}, true)
	MustRegisterLogType("Log", "Desc", Color{1, 1, 1, 1}, Color{0, 0, 0, 1})
	MustRegisterRevisionState("RevState", "icon", "Desc", Color{1, 1, 1, 1}, pb.RevisionStateStyle_REVISION_STATE_STYLE_NORMAL)
	MustRegisterTimelineType("Timeline", "Desc", "icon", 1.0, Color{1, 1, 1, 1}, Color{0, 0, 0, 1}, Color{0.5, 0.5, 0.5, 1}, Color{0, 0, 0, 1}, true, 1, nil)

	chunk := GenerateChunk()

	if diff := cmp.Diff(wantSeverities, chunk.Severities, protocmp.Transform()); diff != "" {
		t.Errorf("chunk.Severities mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(wantVerbs, chunk.Verbs, protocmp.Transform()); diff != "" {
		t.Errorf("chunk.Verbs mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(wantLogTypes, chunk.LogTypes, protocmp.Transform()); diff != "" {
		t.Errorf("chunk.LogTypes mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(wantRevisionStates, chunk.RevisionStates, protocmp.Transform()); diff != "" {
		t.Errorf("chunk.RevisionStates mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(wantTimelineTypes, chunk.TimelineTypes, protocmp.Transform()); diff != "" {
		t.Errorf("chunk.TimelineTypes mismatch (-want +got):\n%s", diff)
	}
}

// TestGenerateChunkHasIconAtlas verifies GenerateChunk includes a valid cached embedded IconAtlas.
func TestGenerateChunkHasIconAtlas(t *testing.T) {
	reset()
	t.Cleanup(reset)

	chunk := GenerateChunk()
	gotAtlas := GetIconAtlas()

	if chunk.IconAtlas == nil {
		t.Fatal("expected IconAtlas not to be nil in TimelineStyleChunk")
	}
	if len(chunk.IconAtlas.MsdfIconImage) != 1 || len(chunk.IconAtlas.MsdfIconImage[0]) == 0 {
		t.Errorf("expected 1 non-empty embedded PNG image in MsdfIconImage, got %d images", len(chunk.IconAtlas.MsdfIconImage))
	}
	if len(chunk.IconAtlas.BmfontJson) == 0 || !json.Valid(chunk.IconAtlas.BmfontJson) {
		t.Error("expected non-empty valid JSON in BmfontJson")
	}
	if len(chunk.IconAtlas.NameToCodepoints) == 0 {
		t.Error("expected populated mapping in NameToCodepoints")
	}
	if chunk.IconAtlas != gotAtlas {
		t.Error("expected chunk.IconAtlas to reuse the cached GetIconAtlas singleton")
	}
}

// TestGenerateChunkWithoutIconAtlas verifies GenerateChunkWithoutIconAtlas returns registered style slices without an IconAtlas and isolates returned slice headers.
func TestGenerateChunkWithoutIconAtlas(t *testing.T) {
	reset()
	t.Cleanup(reset)
	wantChunk := &pb.TimelineStyleChunk{
		Severities: []*pb.Severity{
			{
				Id:              proto.Uint32(1),
				Label:           proto.String("Sev"),
				ShortLabel:      proto.String("S"),
				Order:           proto.Int32(1),
				BackgroundColor: &pb.HDRColor4{R: proto.Float32(1), G: proto.Float32(1), B: proto.Float32(1), A: proto.Float32(1)},
				ForegroundColor: &pb.HDRColor4{R: proto.Float32(0), G: proto.Float32(0), B: proto.Float32(0), A: proto.Float32(1)},
			},
		},
		Verbs: []*pb.Verb{
			{
				Id:              proto.Uint32(1),
				Label:           proto.String("Verb"),
				Visible:         proto.Bool(true),
				BackgroundColor: &pb.HDRColor4{R: proto.Float32(1), G: proto.Float32(1), B: proto.Float32(1), A: proto.Float32(1)},
				ForegroundColor: &pb.HDRColor4{R: proto.Float32(0), G: proto.Float32(0), B: proto.Float32(0), A: proto.Float32(1)},
			},
		},
		LogTypes: []*pb.LogType{
			{
				Id:              proto.Uint32(1),
				Label:           proto.String("Log"),
				Description:     proto.String("Desc"),
				BackgroundColor: &pb.HDRColor4{R: proto.Float32(1), G: proto.Float32(1), B: proto.Float32(1), A: proto.Float32(1)},
				ForegroundColor: &pb.HDRColor4{R: proto.Float32(0), G: proto.Float32(0), B: proto.Float32(0), A: proto.Float32(1)},
			},
		},
		RevisionStates: []*pb.RevisionState{
			{
				Id:              proto.Uint32(1),
				Label:           proto.String("RevState"),
				Icon:            proto.String("icon"),
				Description:     proto.String("Desc"),
				Style:           pb.RevisionStateStyle_REVISION_STATE_STYLE_NORMAL.Enum(),
				BackgroundColor: &pb.HDRColor4{R: proto.Float32(1), G: proto.Float32(1), B: proto.Float32(1), A: proto.Float32(1)},
			},
		},
		TimelineTypes: []*pb.TimelineType{
			{
				Id:                      proto.Uint32(1),
				Label:                   proto.String("Timeline"),
				Description:             proto.String("Desc"),
				Icon:                    proto.String("icon"),
				Height:                  proto.Float32(1.0),
				Visible:                 proto.Bool(true),
				SortPriority:            proto.Int32(1),
				BackgroundColor:         &pb.HDRColor4{R: proto.Float32(1), G: proto.Float32(1), B: proto.Float32(1), A: proto.Float32(1)},
				ForegroundColor:         &pb.HDRColor4{R: proto.Float32(0), G: proto.Float32(0), B: proto.Float32(0), A: proto.Float32(1)},
				TypeChipBackgroundColor: &pb.HDRColor4{R: proto.Float32(0.5), G: proto.Float32(0.5), B: proto.Float32(0.5), A: proto.Float32(1)},
				TypeChipForegroundColor: &pb.HDRColor4{R: proto.Float32(0), G: proto.Float32(0), B: proto.Float32(0), A: proto.Float32(1)},
			},
		},
		IconAtlas: nil,
	}
	MustRegisterSeverity("Sev", "S", Color{1, 1, 1, 1}, Color{0, 0, 0, 1}, 1)
	MustRegisterVerb("Verb", Color{1, 1, 1, 1}, Color{0, 0, 0, 1}, true)
	MustRegisterLogType("Log", "Desc", Color{1, 1, 1, 1}, Color{0, 0, 0, 1})
	MustRegisterRevisionState("RevState", "icon", "Desc", Color{1, 1, 1, 1}, pb.RevisionStateStyle_REVISION_STATE_STYLE_NORMAL)
	MustRegisterTimelineType("Timeline", "Desc", "icon", 1.0, Color{1, 1, 1, 1}, Color{0, 0, 0, 1}, Color{0.5, 0.5, 0.5, 1}, Color{0, 0, 0, 1}, true, 1, nil)

	got := GenerateChunkWithoutIconAtlas()
	isolated := GenerateChunkWithoutIconAtlas()
	isolated.Severities[0] = nil
	isolated.Verbs[0] = nil
	isolated.LogTypes[0] = nil
	isolated.RevisionStates[0] = nil
	isolated.TimelineTypes[0] = nil
	afterMutation := GenerateChunkWithoutIconAtlas()

	if got.IconAtlas != nil {
		t.Errorf("got.IconAtlas = %v, want nil", got.IconAtlas)
	}
	if diff := cmp.Diff(wantChunk, got, protocmp.Transform()); diff != "" {
		t.Errorf("GenerateChunkWithoutIconAtlas() mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff(wantChunk, afterMutation, protocmp.Transform()); diff != "" {
		t.Errorf("GenerateChunkWithoutIconAtlas() after caller slice mutation mismatch (-want +got):\n%s", diff)
	}
}

// TestResetClearsRegistry verifies reset clears all registered style slices and unlocks the registry.
func TestResetClearsRegistry(t *testing.T) {
	reset()
	t.Cleanup(reset)
	MustRegisterSeverity("Sev", "S", Color{1, 1, 1, 1}, Color{0, 0, 0, 1}, 1)
	MustRegisterVerb("Verb", Color{1, 1, 1, 1}, Color{0, 0, 0, 1}, true)
	MustRegisterLogType("Log", "Desc", Color{1, 1, 1, 1}, Color{0, 0, 0, 1})
	MustRegisterRevisionState("RevState", "icon", "Desc", Color{1, 1, 1, 1}, pb.RevisionStateStyle_REVISION_STATE_STYLE_NORMAL)
	MustRegisterTimelineType("Timeline", "Desc", "icon", 1.0, Color{1, 1, 1, 1}, Color{0, 0, 0, 1}, Color{0.5, 0.5, 0.5, 1}, Color{0, 0, 0, 1}, true, 1, nil)
	LockRegistry()

	reset()
	chunkAfterReset := GenerateChunkWithoutIconAtlas()
	postResetVerb := MustRegisterVerb("After Reset", Color{1, 1, 1, 1}, Color{0, 0, 0, 1}, true)

	if diff := cmp.Diff(&pb.TimelineStyleChunk{}, chunkAfterReset, protocmp.Transform()); diff != "" {
		t.Errorf("GenerateChunkWithoutIconAtlas() after reset mismatch (-want +got):\n%s", diff)
	}
	if postResetVerb.Id == nil || *postResetVerb.Id != 1 {
		t.Errorf("post-reset verb ID = %v, want 1", postResetVerb.Id)
	}
}

// TestLockRegistry verifies all style registration functions panic with an informative message after LockRegistry is called.
func TestLockRegistry(t *testing.T) {
	testCases := []struct {
		name      string
		fn        func()
		wantPanic string
	}{
		// Panics when registering a timeline type after the registry is locked.
		{
			name: "RegisterTimelineType",
			fn: func() {
				MustRegisterTimelineType("T", "D", "icon", 1, Color{1, 1, 1, 1}, Color{0, 0, 0, 1}, Color{0, 0, 0, 1}, Color{0, 0, 0, 1}, true, 10, nil)
			},
			wantPanic: `failed to register timeline type style "T": style-related registrations must be done in task/inspection/**/contract packages during package initialization. Did you call it from outside of the contract or not at package initialization timing?`,
		},
		// Panics when registering a severity after the registry is locked.
		{
			name: "RegisterSeverity",
			fn: func() {
				MustRegisterSeverity("S", "S", Color{1, 1, 1, 1}, Color{0, 0, 0, 1}, 1)
			},
			wantPanic: `failed to register severity style "S": style-related registrations must be done in task/inspection/**/contract packages during package initialization. Did you call it from outside of the contract or not at package initialization timing?`,
		},
		// Panics when registering a verb after the registry is locked.
		{
			name: "RegisterVerb",
			fn: func() {
				MustRegisterVerb("V", Color{1, 1, 1, 1}, Color{0, 0, 0, 1}, true)
			},
			wantPanic: `failed to register verb style "V": style-related registrations must be done in task/inspection/**/contract packages during package initialization. Did you call it from outside of the contract or not at package initialization timing?`,
		},
		// Panics when registering a log type after the registry is locked.
		{
			name: "RegisterLogType",
			fn: func() {
				MustRegisterLogType("L", "D", Color{1, 1, 1, 1}, Color{0, 0, 0, 1})
			},
			wantPanic: `failed to register log type style "L": style-related registrations must be done in task/inspection/**/contract packages during package initialization. Did you call it from outside of the contract or not at package initialization timing?`,
		},
		// Panics when registering a revision state after the registry is locked.
		{
			name: "RegisterRevisionState",
			fn: func() {
				MustRegisterRevisionState("R", "I", "D", Color{1, 1, 1, 1}, pb.RevisionStateStyle_REVISION_STATE_STYLE_NORMAL)
			},
			wantPanic: `failed to register revision state style "R": style-related registrations must be done in task/inspection/**/contract packages during package initialization. Did you call it from outside of the contract or not at package initialization timing?`,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			reset()
			t.Cleanup(reset)
			LockRegistry()

			gotPanic := capturePanic(tc.fn)

			if gotPanic == nil {
				t.Fatalf("expected panic, but did not panic")
			}
			msg, ok := gotPanic.(string)
			if !ok {
				t.Fatalf("expected panic message to be a string, got %T", gotPanic)
			}
			if msg != tc.wantPanic {
				t.Errorf("unexpected panic message: got %q, want %q", msg, tc.wantPanic)
			}
		})
	}
}

// TestMustRegisterInvalidColorPanics verifies all registration functions reject out-of-range or NaN colors without mutating the registry.
func TestMustRegisterInvalidColorPanics(t *testing.T) {
	validColor := Color{R: 1, G: 1, B: 1, A: 1}
	invalidNegativeR := Color{R: -1, G: 0, B: 0, A: 1}
	invalidHighG := Color{R: 0, G: 2, B: 0, A: 1}
	invalidNegativeB := Color{R: 0, G: 0, B: -1, A: 1}
	invalidNaNA := Color{R: 0, G: 0, B: 0, A: float32(math.NaN())}

	testCases := []struct {
		name      string
		fn        func()
		wantPanic string
	}{
		// Panics when timeline type backgroundColor is out of range.
		{
			name: "timeline type backgroundColor",
			fn: func() {
				MustRegisterTimelineType("T", "D", "icon", 1, invalidNegativeR, validColor, validColor, validColor, true, 1, nil)
			},
			wantPanic: `invalid background color for timeline type "T": R channel -1.000000 is out of range [0, 1]`,
		},
		// Panics when timeline type foregroundColor is out of range.
		{
			name: "timeline type foregroundColor",
			fn: func() {
				MustRegisterTimelineType("T", "D", "icon", 1, validColor, invalidHighG, validColor, validColor, true, 1, nil)
			},
			wantPanic: `invalid foreground color for timeline type "T": G channel 2.000000 is out of range [0, 1]`,
		},
		// Panics when timeline type typeChipBackgroundColor is out of range.
		{
			name: "timeline type typeChipBackgroundColor",
			fn: func() {
				MustRegisterTimelineType("T", "D", "icon", 1, validColor, validColor, invalidNegativeB, validColor, true, 1, nil)
			},
			wantPanic: `invalid type chip background color for timeline type "T": B channel -1.000000 is out of range [0, 1]`,
		},
		// Panics when timeline type typeChipForegroundColor contains NaN.
		{
			name: "timeline type typeChipForegroundColor",
			fn: func() {
				MustRegisterTimelineType("T", "D", "icon", 1, validColor, validColor, validColor, invalidNaNA, true, 1, nil)
			},
			wantPanic: `invalid type chip foreground color for timeline type "T": A channel NaN is out of range [0, 1]`,
		},
		// Panics when severity backgroundColor is out of range.
		{
			name: "severity backgroundColor",
			fn: func() {
				MustRegisterSeverity("S", "S", invalidNegativeR, validColor, 1)
			},
			wantPanic: `invalid background color for severity "S": R channel -1.000000 is out of range [0, 1]`,
		},
		// Panics when severity foregroundColor is out of range.
		{
			name: "severity foregroundColor",
			fn: func() {
				MustRegisterSeverity("S", "S", validColor, invalidHighG, 1)
			},
			wantPanic: `invalid foreground color for severity "S": G channel 2.000000 is out of range [0, 1]`,
		},
		// Panics when verb backgroundColor is out of range.
		{
			name: "verb backgroundColor",
			fn: func() {
				MustRegisterVerb("V", invalidNegativeB, validColor, true)
			},
			wantPanic: `invalid background color for verb "V": B channel -1.000000 is out of range [0, 1]`,
		},
		// Panics when verb foregroundColor contains NaN.
		{
			name: "verb foregroundColor",
			fn: func() {
				MustRegisterVerb("V", validColor, invalidNaNA, true)
			},
			wantPanic: `invalid foreground color for verb "V": A channel NaN is out of range [0, 1]`,
		},
		// Panics when log type backgroundColor is out of range.
		{
			name: "log type backgroundColor",
			fn: func() {
				MustRegisterLogType("L", "D", invalidNegativeR, validColor)
			},
			wantPanic: `invalid background color for log type "L": R channel -1.000000 is out of range [0, 1]`,
		},
		// Panics when log type foregroundColor is out of range.
		{
			name: "log type foregroundColor",
			fn: func() {
				MustRegisterLogType("L", "D", validColor, invalidHighG)
			},
			wantPanic: `invalid foreground color for log type "L": G channel 2.000000 is out of range [0, 1]`,
		},
		// Panics when revision state backgroundColor contains NaN.
		{
			name: "revision state backgroundColor",
			fn: func() {
				MustRegisterRevisionState("R", "I", "D", invalidNaNA, pb.RevisionStateStyle_REVISION_STATE_STYLE_NORMAL)
			},
			wantPanic: `invalid background color for revision state "R": A channel NaN is out of range [0, 1]`,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			reset()
			t.Cleanup(reset)

			gotPanic := capturePanic(tc.fn)
			gotChunk := GenerateChunkWithoutIconAtlas()

			if gotPanic == nil {
				t.Fatalf("expected panic, but did not panic")
			}
			msg, ok := gotPanic.(string)
			if !ok {
				t.Fatalf("expected panic message to be a string, got %T", gotPanic)
			}
			if msg != tc.wantPanic {
				t.Errorf("panic message = %q, want %q", msg, tc.wantPanic)
			}
			if diff := cmp.Diff(&pb.TimelineStyleChunk{}, gotChunk, protocmp.Transform()); diff != "" {
				t.Errorf("registry mutated after panic (-want +got):\n%s", diff)
			}
		})
	}
}

// TestRegisterTimelineTypeWithSortPolicy verifies sort policy options populate TimelineType.SortPolicyConfig.
func TestRegisterTimelineTypeWithSortPolicy(t *testing.T) {
	testCases := []struct {
		name     string
		sortOpt  TimelineTypeOpt
		wantType *pb.TimelineType
	}{
		// Configures alphabetical sort policy with prioritized timeline names.
		{
			name:    "alphabetical sort policy",
			sortOpt: AlphabeticalSortPolicy("a", "b"),
			wantType: &pb.TimelineType{
				SortPolicyConfig: &pb.TimelineType_AlphabeticalPolicy{
					AlphabeticalPolicy: &pb.AlphabeticalSortPolicy{
						PrioritizedNames: []string{"a", "b"},
					},
				},
			},
		},
		// Configures chronological sort policy with search depth 5.
		{
			name:    "chronological sort policy",
			sortOpt: ChronologicalSortPolicy(5),
			wantType: &pb.TimelineType{
				SortPolicyConfig: &pb.TimelineType_ChronologicalPolicy{
					ChronologicalPolicy: &pb.ChronologicalSortPolicy{
						ChronologicalSearchDepth: proto.Int32(5),
					},
				},
			},
		},
		// Configures grouped chronological sort policy with '-' delimiter.
		{
			name:    "grouped chronological sort policy",
			sortOpt: GroupedChronologicalSortPolicy("-"),
			wantType: &pb.TimelineType{
				SortPolicyConfig: &pb.TimelineType_GroupedChronologicalPolicy{
					GroupedChronologicalPolicy: &pb.GroupedChronologicalSortPolicy{
						Delimiter: proto.String("-"),
					},
				},
			},
		},
		// Leaves SortPolicyConfig nil when no sort policy option is supplied.
		{
			name:     "nil sort policy",
			sortOpt:  nil,
			wantType: &pb.TimelineType{},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			reset()
			t.Cleanup(reset)

			registered := MustRegisterTimelineType("T", "D", "icon", 1, Color{1, 1, 1, 1}, Color{0, 0, 0, 1}, Color{0, 0, 0, 1}, Color{0, 0, 0, 1}, true, 10, tc.sortOpt)

			// Compare only SortPolicyConfig because other fields are verified in TestRegisterTimelineType.
			got := registered.SortPolicyConfig
			want := tc.wantType.SortPolicyConfig
			if diff := cmp.Diff(want, got, protocmp.Transform()); diff != "" {
				t.Errorf("MustRegisterTimelineType() sort policy config mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestRegisterTimelineTypeWithDefaultCollapsed verifies DefaultCollapsed configures default_collapsed alongside optional sort policies.
func TestRegisterTimelineTypeWithDefaultCollapsed(t *testing.T) {
	testCases := []struct {
		name string
		opts []TimelineTypeOpt
		want *pb.TimelineType
	}{
		// Enables default_collapsed without requiring a sort policy.
		{
			name: "default collapsed only",
			opts: []TimelineTypeOpt{DefaultCollapsed()},
			want: &pb.TimelineType{
				Id:               proto.Uint32(1),
				Label:            proto.String("Container"),
				Description:      proto.String("Desc"),
				Icon:             proto.String("icon"),
				Height:           proto.Float32(1.0),
				Visible:          proto.Bool(true),
				SortPriority:     proto.Int32(1),
				DefaultCollapsed: proto.Bool(true),
				BackgroundColor: &pb.HDRColor4{
					R: proto.Float32(1),
					G: proto.Float32(1),
					B: proto.Float32(1),
					A: proto.Float32(1),
				},
				ForegroundColor: &pb.HDRColor4{
					R: proto.Float32(0),
					G: proto.Float32(0),
					B: proto.Float32(0),
					A: proto.Float32(1),
				},
				TypeChipBackgroundColor: &pb.HDRColor4{
					R: proto.Float32(0),
					G: proto.Float32(0),
					B: proto.Float32(0),
					A: proto.Float32(1),
				},
				TypeChipForegroundColor: &pb.HDRColor4{
					R: proto.Float32(1),
					G: proto.Float32(1),
					B: proto.Float32(1),
					A: proto.Float32(1),
				},
			},
		},
		// Applies both a sort policy and default_collapsed when passed together.
		{
			name: "sort policy and default collapsed",
			opts: []TimelineTypeOpt{AlphabeticalSortPolicy("a"), DefaultCollapsed()},
			want: &pb.TimelineType{
				Id:               proto.Uint32(1),
				Label:            proto.String("Container"),
				Description:      proto.String("Desc"),
				Icon:             proto.String("icon"),
				Height:           proto.Float32(1.0),
				Visible:          proto.Bool(true),
				SortPriority:     proto.Int32(1),
				DefaultCollapsed: proto.Bool(true),
				BackgroundColor: &pb.HDRColor4{
					R: proto.Float32(1),
					G: proto.Float32(1),
					B: proto.Float32(1),
					A: proto.Float32(1),
				},
				ForegroundColor: &pb.HDRColor4{
					R: proto.Float32(0),
					G: proto.Float32(0),
					B: proto.Float32(0),
					A: proto.Float32(1),
				},
				TypeChipBackgroundColor: &pb.HDRColor4{
					R: proto.Float32(0),
					G: proto.Float32(0),
					B: proto.Float32(0),
					A: proto.Float32(1),
				},
				TypeChipForegroundColor: &pb.HDRColor4{
					R: proto.Float32(1),
					G: proto.Float32(1),
					B: proto.Float32(1),
					A: proto.Float32(1),
				},
				SortPolicyConfig: &pb.TimelineType_AlphabeticalPolicy{
					AlphabeticalPolicy: &pb.AlphabeticalSortPolicy{
						PrioritizedNames: []string{"a"},
					},
				},
			},
		},
		// Keeps default_collapsed disabled when the option is omitted.
		{
			name: "no options",
			opts: nil,
			want: &pb.TimelineType{
				Id:           proto.Uint32(1),
				Label:        proto.String("Container"),
				Description:  proto.String("Desc"),
				Icon:         proto.String("icon"),
				Height:       proto.Float32(1.0),
				Visible:      proto.Bool(true),
				SortPriority: proto.Int32(1),
				BackgroundColor: &pb.HDRColor4{
					R: proto.Float32(1),
					G: proto.Float32(1),
					B: proto.Float32(1),
					A: proto.Float32(1),
				},
				ForegroundColor: &pb.HDRColor4{
					R: proto.Float32(0),
					G: proto.Float32(0),
					B: proto.Float32(0),
					A: proto.Float32(1),
				},
				TypeChipBackgroundColor: &pb.HDRColor4{
					R: proto.Float32(0),
					G: proto.Float32(0),
					B: proto.Float32(0),
					A: proto.Float32(1),
				},
				TypeChipForegroundColor: &pb.HDRColor4{
					R: proto.Float32(1),
					G: proto.Float32(1),
					B: proto.Float32(1),
					A: proto.Float32(1),
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			reset()
			t.Cleanup(reset)

			registered := MustRegisterTimelineType("Container", "Desc", "icon", 1.0, ColorWhite, ColorBlack, ColorBlack, ColorWhite, true, 1, tc.opts...)
			chunk := GenerateChunkWithoutIconAtlas()

			if diff := cmp.Diff(tc.want, registered, protocmp.Transform()); diff != "" {
				t.Errorf("MustRegisterTimelineType() mismatch (-want +got):\n%s", diff)
			}
			if diff := cmp.Diff([]*pb.TimelineType{tc.want}, chunk.TimelineTypes, protocmp.Transform()); diff != "" {
				t.Errorf("chunk.TimelineTypes mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
