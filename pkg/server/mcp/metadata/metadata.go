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

// Package metadata propagates request-scoped MCP response metadata via context.Context
// so observing middleware can read structured attributes without parsing Markdown output.
package metadata

import (
	"context"
	"sync"
)

// ValidationSummary holds aggregate counts from MCP report validation.
type ValidationSummary struct {
	// InspectionCount counts the deduplicated inspections checked during report validation.
	InspectionCount int
	// CheckedSpanCount counts the inline code spans extracted from the report.
	CheckedSpanCount int
	// TotalFindings counts the validation findings across all executed rules.
	TotalFindings int
	// LogExistenceFindings counts the findings reported by the log-existence rule.
	LogExistenceFindings int
	// ErrorFindings counts findings with error severity across all executed rules.
	ErrorFindings int
	// WarningFindings counts findings with warning severity across all executed rules.
	WarningFindings int
}

// Snapshot holds an immutable point-in-time copy of recorded MCP response metadata.
type Snapshot struct {
	// HasMore reports whether the response has additional paginated pages or byte chunks retrievable via a continuation cursor.
	HasMore bool
	// ErrorCode holds the machine-readable tool error code, or an empty string when no tool error occurred.
	ErrorCode string
	// ResourceTemplate holds the matched static resource URI or RFC 6570 URI template, or an empty string if no resource handler matched.
	ResourceTemplate string
	// ValidationSummary holds aggregate validation counts when report validation ran, or nil otherwise.
	ValidationSummary *ValidationSummary
}

// Recorder collects structured MCP response metadata for a single request in a concurrency-safe manner.
type Recorder struct {
	mu       sync.Mutex
	snapshot Snapshot
}

type contextKey struct{}

// WithRecorder attaches a new Recorder to ctx and returns both, reusing an existing Recorder when ctx already carries one.
// Passing a nil ctx falls back to context.Background().
func WithRecorder(ctx context.Context) (context.Context, *Recorder) {
	if ctx == nil {
		ctx = context.Background()
	}
	if existing, ok := FromContext(ctx); ok {
		return ctx, existing
	}
	rec := &Recorder{}
	return context.WithValue(ctx, contextKey{}, rec), rec
}

// Snapshot returns a concurrency-safe copy of all recorded metadata, deep-copying ValidationSummary when present.
func (r *Recorder) Snapshot() Snapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	snap := r.snapshot
	if r.snapshot.ValidationSummary != nil {
		copied := *r.snapshot.ValidationSummary
		snap.ValidationSummary = &copied
	}
	return snap
}

// FromContext returns the Recorder stored in ctx, or (nil, false) when ctx is nil or carries no Recorder.
func FromContext(ctx context.Context) (*Recorder, bool) {
	if ctx == nil {
		return nil, false
	}
	rec, ok := ctx.Value(contextKey{}).(*Recorder)
	if !ok || rec == nil {
		return nil, false
	}
	return rec, true
}

// SetHasMore records whether the response has additional paginated pages or byte chunks retrievable via a continuation cursor.
// It is a safe no-op when ctx is nil or carries no Recorder.
func SetHasMore(ctx context.Context, hasMore bool) {
	rec, ok := FromContext(ctx)
	if !ok {
		return
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	rec.snapshot.HasMore = hasMore
}

// SetErrorCode records the machine-readable tool error code for the current MCP request.
// It is a safe no-op when ctx is nil or carries no Recorder.
func SetErrorCode(ctx context.Context, code string) {
	rec, ok := FromContext(ctx)
	if !ok {
		return
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	rec.snapshot.ErrorCode = code
}

// SetResourceTemplate records the matched static resource URI or RFC 6570 URI template for the current MCP request.
// It is a safe no-op when ctx is nil or carries no Recorder.
func SetResourceTemplate(ctx context.Context, uriTemplate string) {
	rec, ok := FromContext(ctx)
	if !ok {
		return
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	rec.snapshot.ResourceTemplate = uriTemplate
}

// SetValidationSummary records aggregate report validation counts for the current MCP request.
// It is a safe no-op when ctx is nil or carries no Recorder.
func SetValidationSummary(ctx context.Context, summary ValidationSummary) {
	rec, ok := FromContext(ctx)
	if !ok {
		return
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	copied := summary
	rec.snapshot.ValidationSummary = &copied
}
