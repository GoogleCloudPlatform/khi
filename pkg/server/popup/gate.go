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
	"sync"
)

// DenyTracker records confirmation keys declined by the user so callers can suppress repeated prompts.
type DenyTracker struct {
	mu     sync.RWMutex
	denied map[string]struct{}
}

// ConfirmOption configures behavior for a single ConfirmationGate.Confirm invocation.
type ConfirmOption func(*confirmConfig)

// ConfirmationGate coordinates persistent approvals, non-interactive deferral, and deduplicated interactive confirmation popups.
type ConfirmationGate struct {
	manager  *PopupManager
	store    *ApprovalStore
	mu       sync.Mutex
	inflight map[string]*activeConfirmation
}

type confirmConfig struct {
	forceNonInteractive bool
	dismissCh           <-chan struct{}
	denyTracker         *DenyTracker
}

type activeConfirmation struct {
	done         chan struct{}
	cancel       context.CancelFunc
	waiters      int
	dismissed    bool
	denyTrackers []*DenyTracker
	approved     bool
	err          error
}

type flightJoinResult struct {
	flight    *activeConfirmation
	flightCtx context.Context
	created   bool
	resolved  bool
	approved  bool
}

// WithForceNonInteractive forces Confirm to skip interactive popups and record the request as pending.
func WithForceNonInteractive() ConfirmOption {
	return func(cfg *confirmConfig) {
		cfg.forceNonInteractive = true
	}
}

// WithDismissCh supplies a channel whose signal dismisses the active confirmation popup without recording a denial.
func WithDismissCh(ch <-chan struct{}) ConfirmOption {
	return func(cfg *confirmConfig) {
		cfg.dismissCh = ch
	}
}

// WithDenyTracker attaches a DenyTracker that suppresses prompts for keys already declined and records new declines.
func WithDenyTracker(tracker *DenyTracker) ConfirmOption {
	return func(cfg *confirmConfig) {
		cfg.denyTracker = tracker
	}
}

// NewDenyTracker creates an empty DenyTracker.
func NewDenyTracker() *DenyTracker {
	return &DenyTracker{
		denied: make(map[string]struct{}),
	}
}

// MarkDenied records key as declined.
func (d *DenyTracker) MarkDenied(key string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.denied[key] = struct{}{}
}

// IsDenied reports whether key has been marked as declined.
func (d *DenyTracker) IsDenied(key string) bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	_, ok := d.denied[key]
	return ok
}

// NewConfirmationGate creates a ConfirmationGate backed by manager and store.
func NewConfirmationGate(manager *PopupManager, store *ApprovalStore) *ConfirmationGate {
	return &ConfirmationGate{
		manager:  manager,
		store:    store,
		inflight: make(map[string]*activeConfirmation),
	}
}

// Confirm checks whether req is already approved, defers non-interactive callers with ErrApprovalRequired,
// or displays a deduplicated interactive confirmation popup until resolved, canceled, or dismissed.
func (g *ConfirmationGate) Confirm(ctx context.Context, req ConfirmRequest, opts ...ConfirmOption) (bool, error) {
	var cfg confirmConfig
	for _, opt := range opts {
		opt(&cfg)
	}

	if g.store.IsApproved(req.Key) {
		return true, nil
	}
	if cfg.forceNonInteractive || IsNonInteractive(ctx) || !g.manager.HasSubscribers() {
		g.store.RecordPending(req)
		if collector, ok := PendingCollectorFromContext(ctx); ok {
			collector.Record(req)
		}
		return false, &ErrApprovalRequired{Request: req}
	}
	if cfg.denyTracker != nil && cfg.denyTracker.IsDenied(req.Key) {
		return false, nil
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}

	joined := g.joinOrStartFlight(ctx, req.Key, cfg.denyTracker)
	if joined.resolved {
		return joined.approved, nil
	}
	if joined.created {
		go g.runConfirmation(joined.flightCtx, req, joined.flight)
	}

	return g.waitForFlight(ctx, joined.flight, cfg.dismissCh)
}

func (g *ConfirmationGate) joinOrStartFlight(ctx context.Context, key string, denyTracker *DenyTracker) flightJoinResult {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.store.IsApproved(key) {
		return flightJoinResult{resolved: true, approved: true}
	}
	if denyTracker != nil && denyTracker.IsDenied(key) {
		return flightJoinResult{resolved: true}
	}

	flight, exists := g.inflight[key]
	var flightCtx context.Context
	if !exists {
		var cancel context.CancelFunc
		flightCtx, cancel = context.WithCancel(context.WithoutCancel(ctx))
		flight = &activeConfirmation{
			done:   make(chan struct{}),
			cancel: cancel,
		}
		g.inflight[key] = flight
	}
	flight.waiters++
	if denyTracker != nil {
		flight.denyTrackers = append(flight.denyTrackers, denyTracker)
	}
	return flightJoinResult{
		flight:    flight,
		flightCtx: flightCtx,
		created:   !exists,
	}
}

func (g *ConfirmationGate) waitForFlight(ctx context.Context, flight *activeConfirmation, dismissCh <-chan struct{}) (bool, error) {
	select {
	case <-flight.done:
		if flight.approved {
			return true, nil
		}
		return false, flight.err
	case <-ctx.Done():
		g.mu.Lock()
		flight.waiters--
		if flight.waiters == 0 {
			flight.cancel()
		}
		g.mu.Unlock()
		return false, ctx.Err()
	case <-dismissCh:
		g.mu.Lock()
		flight.dismissed = true
		flight.cancel()
		g.mu.Unlock()
		<-flight.done
		return flight.approved, nil
	}
}

func (g *ConfirmationGate) runConfirmation(flightCtx context.Context, req ConfirmRequest, flight *activeConfirmation) {
	defer flight.cancel()

	form := &ConfirmPopupForm{
		Title:        req.Title,
		Description:  req.Description,
		ConfirmLabel: req.ConfirmLabel,
		CancelLabel:  req.CancelLabel,
	}
	result, err := g.manager.ShowPopupWithContext(flightCtx, form)

	g.mu.Lock()
	defer g.mu.Unlock()
	switch {
	case err != nil:
		if !flight.dismissed {
			flight.err = err
		}
	case result == ConfirmPopupResultConfirmed:
		// Record approval before clearing inflight or closing done so returning callers observe the approved state immediately.
		g.store.Approve(req.Key)
		flight.approved = true
	default:
		// Mark every attached tracker before unblocking waiters so immediate retries do not reopen the popup.
		for _, tracker := range flight.denyTrackers {
			tracker.MarkDenied(req.Key)
		}
	}
	if g.inflight[req.Key] == flight {
		delete(g.inflight, req.Key)
	}
	close(flight.done)
}
