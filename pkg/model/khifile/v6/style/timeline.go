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
	"embed"
	"encoding/json"
	"fmt"
	"slices"
	"sync"

	"google.golang.org/protobuf/proto"

	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
)

//go:embed assets
var assetsFS embed.FS

var (
	iconAtlasOnce   sync.Once
	cachedIconAtlas *pb.IconAtlas
)

var (
	mu             sync.RWMutex
	locked         bool
	severities     []*pb.Severity
	verbs          []*pb.Verb
	logTypes       []*pb.LogType
	revisionStates []*pb.RevisionState
	timelineTypes  []*pb.TimelineType
)

var (
	_ TimelineTypeOpt = (*alphabeticalSortOpt)(nil)
	_ TimelineTypeOpt = (*chronologicalSortOpt)(nil)
	_ TimelineTypeOpt = (*groupedChronologicalSortOpt)(nil)
	_ TimelineTypeOpt = (*defaultCollapsedOpt)(nil)
)

// TimelineTypeOpt configures optional properties on a TimelineType during registration.
type TimelineTypeOpt interface {
	// ApplyToTimelineType applies the option configuration to the given TimelineType.
	ApplyToTimelineType(t *pb.TimelineType)
}

type alphabeticalSortOpt struct {
	prioritizedNames []string
}

type chronologicalSortOpt struct {
	chronologicalSearchDepth int32
}

type groupedChronologicalSortOpt struct {
	delimiter string
}

type defaultCollapsedOpt struct{}

// GetIconAtlas returns the embedded IconAtlas instance cached globally.
func GetIconAtlas() *pb.IconAtlas {
	iconAtlasOnce.Do(func() {
		iconCodepointsBytes, err := assetsFS.ReadFile("assets/zzz-icon-codepoints.json")
		if err != nil {
			panic("failed to read embedded zzz-icon-codepoints.json: " + err.Error())
		}

		materialIconsMSDFJSONBytes, err := assetsFS.ReadFile("assets/zzz-material-icons-msdf.json")
		if err != nil {
			panic("failed to read embedded zzz-material-icons-msdf.json: " + err.Error())
		}

		materialIconsMSDFPNGBytes, err := assetsFS.ReadFile("assets/zzz-material-icons-msdf.png")
		if err != nil {
			panic("failed to read embedded zzz-material-icons-msdf.png: " + err.Error())
		}

		var codepoints map[string]string
		if err := json.Unmarshal(iconCodepointsBytes, &codepoints); err != nil {
			panic("failed to unmarshal embedded zzz-icon-codepoints.json: " + err.Error())
		}

		cachedIconAtlas = &pb.IconAtlas{
			MsdfIconImage:    [][]byte{materialIconsMSDFPNGBytes},
			BmfontJson:       materialIconsMSDFJSONBytes,
			NameToCodepoints: codepoints,
		}
	})
	return cachedIconAtlas
}

// LockRegistry locks the timeline style registry, preventing any further style registrations.
// This must be called after task registration has completed.
func LockRegistry() {
	mu.Lock()
	defer mu.Unlock()
	locked = true
}

// AlphabeticalSortPolicy returns a TimelineTypeOpt that configures a timeline type to sort its child timelines alphabetically.
// prioritizedNames is a list of timeline names that should appear first in the specified order.
func AlphabeticalSortPolicy(prioritizedNames ...string) TimelineTypeOpt {
	return &alphabeticalSortOpt{
		prioritizedNames: prioritizedNames,
	}
}

// ChronologicalSortPolicy returns a TimelineTypeOpt that configures a timeline type to sort its child timelines chronologically.
// chronologicalSearchDepth defines the maximum recursion depth for searching child timelines to find the oldest log entry; values <= 0 allow unlimited depth.
func ChronologicalSortPolicy(chronologicalSearchDepth int32) TimelineTypeOpt {
	return &chronologicalSortOpt{
		chronologicalSearchDepth: chronologicalSearchDepth,
	}
}

// GroupedChronologicalSortPolicy returns a TimelineTypeOpt that configures a timeline type to sort its child timelines hierarchically by grouping tokens with a delimiter and ordering them chronologically.
func GroupedChronologicalSortPolicy(delimiter string) TimelineTypeOpt {
	return &groupedChronologicalSortOpt{
		delimiter: delimiter,
	}
}

// DefaultCollapsed returns a TimelineTypeOpt that marks a timeline type as collapsed by default when it has children.
func DefaultCollapsed() TimelineTypeOpt {
	return &defaultCollapsedOpt{}
}

// MustRegisterTimelineType registers a TimelineType, assigns a unique ID to it,
// and returns the generated pointer. This allows for global inline initialization in inspection packages.
func MustRegisterTimelineType(label string, description string, icon string, height float32, backgroundColor Color, foregroundColor Color, typeChipBackgroundColor Color, typeChipForegroundColor Color, visible bool, sortPriority int32, opts ...TimelineTypeOpt) *pb.TimelineType {
	mustVerifyColor(backgroundColor, "background", "timeline type", label)
	mustVerifyColor(foregroundColor, "foreground", "timeline type", label)
	mustVerifyColor(typeChipBackgroundColor, "type chip background", "timeline type", label)
	mustVerifyColor(typeChipForegroundColor, "type chip foreground", "timeline type", label)

	mu.Lock()
	defer mu.Unlock()

	mustEnsureRegistryUnlocked("timeline type", label)

	id := uint32(len(timelineTypes) + 1)
	timelineType := &pb.TimelineType{
		Id:                      proto.Uint32(id),
		Label:                   proto.String(label),
		Description:             proto.String(description),
		Icon:                    proto.String(icon),
		Height:                  proto.Float32(height),
		BackgroundColor:         backgroundColor.toProto(),
		ForegroundColor:         foregroundColor.toProto(),
		TypeChipBackgroundColor: typeChipBackgroundColor.toProto(),
		TypeChipForegroundColor: typeChipForegroundColor.toProto(),
		Visible:                 proto.Bool(visible),
		SortPriority:            proto.Int32(sortPriority),
	}
	for _, opt := range opts {
		if opt != nil {
			opt.ApplyToTimelineType(timelineType)
		}
	}
	timelineTypes = append(timelineTypes, timelineType)
	return timelineType
}

// MustRegisterSeverity registers a Severity, assigns a unique ID to it,
// and returns the generated pointer.
func MustRegisterSeverity(label string, shortLabel string, backgroundColor Color, foregroundColor Color, order int32) *pb.Severity {
	mustVerifyColor(backgroundColor, "background", "severity", label)
	mustVerifyColor(foregroundColor, "foreground", "severity", label)

	mu.Lock()
	defer mu.Unlock()

	mustEnsureRegistryUnlocked("severity", label)

	id := uint32(len(severities) + 1)
	severity := &pb.Severity{
		Id:              proto.Uint32(id),
		Label:           proto.String(label),
		ShortLabel:      proto.String(shortLabel),
		BackgroundColor: backgroundColor.toProto(),
		ForegroundColor: foregroundColor.toProto(),
		Order:           proto.Int32(order),
	}
	severities = append(severities, severity)
	return severity
}

// MustRegisterVerb registers a Verb, assigns a unique ID to it,
// and returns the generated pointer.
func MustRegisterVerb(label string, backgroundColor Color, foregroundColor Color, visible bool) *pb.Verb {
	mustVerifyColor(backgroundColor, "background", "verb", label)
	mustVerifyColor(foregroundColor, "foreground", "verb", label)

	mu.Lock()
	defer mu.Unlock()

	mustEnsureRegistryUnlocked("verb", label)

	id := uint32(len(verbs) + 1)
	verb := &pb.Verb{
		Id:              proto.Uint32(id),
		Label:           proto.String(label),
		BackgroundColor: backgroundColor.toProto(),
		ForegroundColor: foregroundColor.toProto(),
		Visible:         proto.Bool(visible),
	}
	verbs = append(verbs, verb)
	return verb
}

// MustRegisterLogType registers a LogType, assigns a unique ID to it,
// and returns the generated pointer.
func MustRegisterLogType(label string, description string, backgroundColor Color, foregroundColor Color) *pb.LogType {
	mustVerifyColor(backgroundColor, "background", "log type", label)
	mustVerifyColor(foregroundColor, "foreground", "log type", label)

	mu.Lock()
	defer mu.Unlock()

	mustEnsureRegistryUnlocked("log type", label)

	id := uint32(len(logTypes) + 1)
	logType := &pb.LogType{
		Id:              proto.Uint32(id),
		Label:           proto.String(label),
		Description:     proto.String(description),
		BackgroundColor: backgroundColor.toProto(),
		ForegroundColor: foregroundColor.toProto(),
	}
	logTypes = append(logTypes, logType)
	return logType
}

// MustRegisterRevisionState registers a RevisionState, assigns a unique ID to it,
// and returns the generated pointer.
func MustRegisterRevisionState(label string, icon string, description string, backgroundColor Color, style pb.RevisionStateStyle) *pb.RevisionState {
	mustVerifyColor(backgroundColor, "background", "revision state", label)

	mu.Lock()
	defer mu.Unlock()

	mustEnsureRegistryUnlocked("revision state", label)

	id := uint32(len(revisionStates) + 1)
	revisionState := &pb.RevisionState{
		Id:              proto.Uint32(id),
		Label:           proto.String(label),
		Icon:            proto.String(icon),
		Description:     proto.String(description),
		BackgroundColor: backgroundColor.toProto(),
		Style:           &style,
	}
	revisionStates = append(revisionStates, revisionState)
	return revisionState
}

// GenerateChunk generates the final TimelineStyleChunk containing all registered styles and the embedded icon atlas.
func GenerateChunk() *pb.TimelineStyleChunk {
	chunk := GenerateChunkWithoutIconAtlas()
	chunk.IconAtlas = GetIconAtlas()
	return chunk
}

// GenerateChunkWithoutIconAtlas generates a TimelineStyleChunk containing all registered styles with a nil IconAtlas.
// Callers such as icon font generation and fallback metadata inspection use this to inspect registered styles without loading the embedded icon atlas.
func GenerateChunkWithoutIconAtlas() *pb.TimelineStyleChunk {
	mu.RLock()
	defer mu.RUnlock()

	// Create shallow copies of the slices to avoid concurrent modification issues
	// if someone decides to append while another is iterating over the chunk.
	return &pb.TimelineStyleChunk{
		Severities:     slices.Clone(severities),
		Verbs:          slices.Clone(verbs),
		LogTypes:       slices.Clone(logTypes),
		RevisionStates: slices.Clone(revisionStates),
		TimelineTypes:  slices.Clone(timelineTypes),
		IconAtlas:      nil,
	}
}

// ApplyToTimelineType applies the alphabetical sort policy configuration to the given TimelineType.
func (o *alphabeticalSortOpt) ApplyToTimelineType(timelineType *pb.TimelineType) {
	timelineType.SortPolicyConfig = &pb.TimelineType_AlphabeticalPolicy{
		AlphabeticalPolicy: &pb.AlphabeticalSortPolicy{
			PrioritizedNames: o.prioritizedNames,
		},
	}
}

// ApplyToTimelineType applies the chronological sort policy configuration to the given TimelineType.
func (o *chronologicalSortOpt) ApplyToTimelineType(timelineType *pb.TimelineType) {
	timelineType.SortPolicyConfig = &pb.TimelineType_ChronologicalPolicy{
		ChronologicalPolicy: &pb.ChronologicalSortPolicy{
			ChronologicalSearchDepth: proto.Int32(o.chronologicalSearchDepth),
		},
	}
}

// ApplyToTimelineType applies the grouped chronological sort policy configuration to the given TimelineType.
func (o *groupedChronologicalSortOpt) ApplyToTimelineType(timelineType *pb.TimelineType) {
	timelineType.SortPolicyConfig = &pb.TimelineType_GroupedChronologicalPolicy{
		GroupedChronologicalPolicy: &pb.GroupedChronologicalSortPolicy{
			Delimiter: proto.String(o.delimiter),
		},
	}
}

// ApplyToTimelineType enables default_collapsed on the given TimelineType.
func (o *defaultCollapsedOpt) ApplyToTimelineType(timelineType *pb.TimelineType) {
	timelineType.DefaultCollapsed = proto.Bool(true)
}

func mustVerifyColor(color Color, role string, styleKind string, label string) {
	if err := color.Verify(); err != nil {
		panic(fmt.Sprintf("invalid %s color for %s %q: %v", role, styleKind, label, err))
	}
}

func mustEnsureRegistryUnlocked(styleKind string, label string) {
	if locked {
		panic(fmt.Sprintf("failed to register %s style %q: style-related registrations must be done in task/inspection/**/contract packages during package initialization. Did you call it from outside of the contract or not at package initialization timing?", styleKind, label))
	}
}

// reset clears the registry to avoid state leakage across unit tests in this package.
func reset() {
	mu.Lock()
	defer mu.Unlock()
	severities = nil
	verbs = nil
	logTypes = nil
	revisionStates = nil
	timelineTypes = nil
	locked = false
}
