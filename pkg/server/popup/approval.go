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

package popup

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"
)

// ConfirmRequest describes a confirmation prompt keyed for deduplication, persistence, and non-interactive reporting.
type ConfirmRequest struct {
	// Key uniquely identifies the approval subject across retries and sessions.
	Key string
	// Title is shown as the confirmation prompt heading.
	Title string
	// Description explains what action requires confirmation.
	Description string
	// ConfirmLabel overrides the confirm button label when non-empty.
	ConfirmLabel string
	// CancelLabel overrides the cancel button label when non-empty.
	CancelLabel string
	// NonInteractiveGuidance explains how to resolve the confirmation without an interactive UI.
	NonInteractiveGuidance string
}

// ErrApprovalRequired reports that a confirmation cannot be collected interactively and must be approved explicitly.
type ErrApprovalRequired struct {
	// Request holds the confirmation request that still requires approval.
	Request ConfirmRequest
}

// ApprovalStore stores approved confirmation keys and pending non-interactive confirmation requests in memory.
type ApprovalStore struct {
	mu       sync.RWMutex
	approved map[string]struct{}
	pending  map[string]ConfirmRequest
	version  uint64
}

// PendingCollector collects deduplicated confirmation requests encountered during a single dry run.
type PendingCollector struct {
	mu      sync.Mutex
	pending map[string]ConfirmRequest
}

type nonInteractiveContextKey struct{}

type pendingCollectorContextKey struct{}

// WithNonInteractive returns a child context marked as non-interactive so confirmation prompts defer instead of blocking.
func WithNonInteractive(ctx context.Context) context.Context {
	return context.WithValue(ctx, nonInteractiveContextKey{}, true)
}

// IsNonInteractive reports whether ctx is marked as non-interactive.
func IsNonInteractive(ctx context.Context) bool {
	nonInteractive, _ := ctx.Value(nonInteractiveContextKey{}).(bool)
	return nonInteractive
}

// WithPendingCollector attaches a fresh PendingCollector to ctx and returns both.
func WithPendingCollector(ctx context.Context) (context.Context, *PendingCollector) {
	collector := NewPendingCollector()
	return context.WithValue(ctx, pendingCollectorContextKey{}, collector), collector
}

// PendingCollectorFromContext retrieves the PendingCollector attached to ctx, if any.
func PendingCollectorFromContext(ctx context.Context) (*PendingCollector, bool) {
	collector, ok := ctx.Value(pendingCollectorContextKey{}).(*PendingCollector)
	return collector, ok && collector != nil
}

// Error returns a descriptive message identifying the unapproved confirmation key and title.
func (e *ErrApprovalRequired) Error() string {
	return fmt.Sprintf("approval required for %q: %s", e.Request.Key, e.Request.Title)
}

// NewApprovalStore creates an empty ApprovalStore.
func NewApprovalStore() *ApprovalStore {
	return &ApprovalStore{
		approved: make(map[string]struct{}),
		pending:  make(map[string]ConfirmRequest),
	}
}

// Approve marks key as approved, removes any pending entry for it, and increments the store version.
func (s *ApprovalStore) Approve(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.approved[key] = struct{}{}
	delete(s.pending, key)
	s.version++
}

// IsApproved reports whether key has been approved.
func (s *ApprovalStore) IsApproved(key string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.approved[key]
	return ok
}

// ApprovedKeys returns all approved confirmation keys sorted in ascending lexicographical order.
func (s *ApprovalStore) ApprovedKeys() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Sorted(maps.Keys(s.approved))
}

// Version returns the monotonically increasing mutation counter incremented by Approve.
func (s *ApprovalStore) Version() uint64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.version
}

// RecordPending stores req as pending unless its key is already approved.
func (s *ApprovalStore) RecordPending(req ConfirmRequest) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.approved[req.Key]; ok {
		return
	}
	s.pending[req.Key] = req
}

// Pending returns the pending confirmation request registered under key, if present.
func (s *ApprovalStore) Pending(key string) (ConfirmRequest, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	req, ok := s.pending[key]
	return req, ok
}

// ListPending returns all pending confirmation requests sorted by Key in ascending order.
func (s *ApprovalStore) ListPending() []ConfirmRequest {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return sortedConfirmRequests(s.pending)
}

// NewPendingCollector creates an empty PendingCollector.
func NewPendingCollector() *PendingCollector {
	return &PendingCollector{
		pending: make(map[string]ConfirmRequest),
	}
}

// Record stores req in the collector, replacing any earlier entry with the same Key.
func (c *PendingCollector) Record(req ConfirmRequest) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pending[req.Key] = req
}

// List returns all collected confirmation requests deduplicated and sorted by Key in ascending order.
func (c *PendingCollector) List() []ConfirmRequest {
	c.mu.Lock()
	defer c.mu.Unlock()
	return sortedConfirmRequests(c.pending)
}

func sortedConfirmRequests(requests map[string]ConfirmRequest) []ConfirmRequest {
	if len(requests) == 0 {
		return nil
	}
	keys := slices.Sorted(maps.Keys(requests))
	result := make([]ConfirmRequest, len(keys))
	for i, key := range keys {
		result[i] = requests[key]
	}
	return result
}
