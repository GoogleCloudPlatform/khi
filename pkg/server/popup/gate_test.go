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
	"errors"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/testing/protocmp"

	apiv1 "github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1"
)

type confirmOutcome struct {
	approved bool
	err      error
}

// TestConfirmationGate_AlreadyApproved verifies Confirm succeeds immediately without displaying a popup once a key is approved.
func TestConfirmationGate_AlreadyApproved(t *testing.T) {
	t.Parallel()
	pm := NewPopupManager()
	store := NewApprovalStore()
	store.Approve("k1")
	gate := NewConfirmationGate(pm, store)

	approved, err := gate.Confirm(WithNonInteractive(context.Background()), ConfirmRequest{Key: "k1", Title: "Step"})

	if err != nil {
		t.Fatalf("Confirm() unexpected error: %v", err)
	}
	if !approved {
		t.Error("Confirm() approved = false, want true")
	}
}

// TestConfirmationGate_NonInteractive verifies Confirm records pending requests and returns ErrApprovalRequired under all non-interactive conditions.
func TestConfirmationGate_NonInteractive(t *testing.T) {
	t.Parallel()
	testCases := []struct {
		name           string
		nonInteractive bool
		forceOption    bool
		withCollector  bool
	}{
		// Defers when context carries WithNonInteractive and no PendingCollector is present in ctx.
		{
			name:           "non-interactive context without collector",
			nonInteractive: true,
			withCollector:  false,
		},
		// Defers when context carries WithNonInteractive and records into the attached PendingCollector.
		{
			name:           "non-interactive context with collector",
			nonInteractive: true,
			withCollector:  true,
		},
		// Defers when WithForceNonInteractive is supplied and no PendingCollector is present in ctx.
		{
			name:          "force non-interactive option without collector",
			forceOption:   true,
			withCollector: false,
		},
		// Defers when WithForceNonInteractive is supplied and records into the attached PendingCollector.
		{
			name:          "force non-interactive option with collector",
			forceOption:   true,
			withCollector: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pm := NewPopupManager()
			store := NewApprovalStore()
			gate := NewConfirmationGate(pm, store)
			ctx := context.Background()
			var collector *PendingCollector
			if tc.withCollector {
				ctx, collector = WithPendingCollector(ctx)
			}
			if tc.nonInteractive {
				ctx = WithNonInteractive(ctx)
			}
			var opts []ConfirmOption
			if tc.forceOption {
				opts = append(opts, WithForceNonInteractive())
			}
			req := ConfirmRequest{
				Key:                    "step/run",
				Title:                  "Run Step",
				Description:            "Confirm step execution.",
				NonInteractiveGuidance: "Approve via CLI or MCP.",
			}

			approved, err := gate.Confirm(ctx, req, opts...)

			if approved {
				t.Error("Confirm() approved = true, want false")
			}
			var approvalErr *ErrApprovalRequired
			if !errors.As(err, &approvalErr) {
				t.Fatalf("Confirm() error = %v, want *ErrApprovalRequired", err)
			}
			if diff := cmp.Diff(req, approvalErr.Request); diff != "" {
				t.Errorf("ErrApprovalRequired.Request mismatch (-want +got):\n%s", diff)
			}
			gotStored, found := store.Pending(req.Key)
			if !found {
				t.Fatalf("store.Pending(%q) found = false, want true", req.Key)
			}
			if diff := cmp.Diff(req, gotStored); diff != "" {
				t.Errorf("store.Pending() mismatch (-want +got):\n%s", diff)
			}
			if tc.withCollector {
				if diff := cmp.Diff([]ConfirmRequest{req}, collector.List()); diff != "" {
					t.Errorf("collector.List() mismatch (-want +got):\n%s", diff)
				}
			}
		})
	}
}

// TestConfirmationGate_DeduplicatesConcurrentConfirm verifies concurrent callers for the same key share one popup and observe approval immediately upon return.
func TestConfirmationGate_DeduplicatesConcurrentConfirm(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		pm := NewPopupManager()
		events, unsub := pm.Subscribe()
		defer unsub()
		<-events
		store := NewApprovalStore()
		gate := NewConfirmationGate(pm, store)
		req := ConfirmRequest{Key: "shared-key", Title: "Shared Prompt"}

		res1Ch := make(chan confirmOutcome, 1)
		res2Ch := make(chan confirmOutcome, 1)
		go func() {
			ok, err := gate.Confirm(context.Background(), req)
			res1Ch <- confirmOutcome{approved: ok, err: err}
		}()
		go func() {
			ok, err := gate.Confirm(context.Background(), req)
			res2Ch <- confirmOutcome{approved: ok, err: err}
		}()
		opened := <-events
		synctest.Wait()
		if err := pm.Answer(context.Background(), newConfirmSubmitRequest(opened.Form.Id, true)); err != nil {
			t.Fatalf("Answer() failed: %v", err)
		}
		res1 := <-res1Ch
		res2 := <-res2Ch
		approvedAfter := store.IsApproved("shared-key")
		dismissed := <-events

		if res1.err != nil || !res1.approved {
			t.Errorf("caller 1 outcome = %+v, want (true, nil)", res1)
		}
		if res2.err != nil || !res2.approved {
			t.Errorf("caller 2 outcome = %+v, want (true, nil)", res2)
		}
		if !approvedAfter {
			t.Error("store.IsApproved(shared-key) = false after confirm, want true")
		}
		if dismissed.Type != PopupEventTypeDismissed {
			t.Errorf("second event Type = %v, want %v", dismissed.Type, PopupEventTypeDismissed)
		}
		select {
		case extra := <-events:
			t.Errorf("unexpected extra popup event: %+v", extra)
		default:
		}
	})
}

// TestConfirmationGate_CancelMarksAllDenyTrackers verifies declining a shared confirmation marks every attached DenyTracker and suppresses subsequent prompts for those trackers.
func TestConfirmationGate_CancelMarksAllDenyTrackers(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		pm := NewPopupManager()
		events, unsub := pm.Subscribe()
		defer unsub()
		<-events
		store := NewApprovalStore()
		gate := NewConfirmationGate(pm, store)
		tracker1 := NewDenyTracker()
		tracker2 := NewDenyTracker()
		req := ConfirmRequest{Key: "deny-key", Title: "Decline Prompt"}

		res1Ch := make(chan confirmOutcome, 1)
		res2Ch := make(chan confirmOutcome, 1)
		go func() {
			ok, err := gate.Confirm(context.Background(), req, WithDenyTracker(tracker1))
			res1Ch <- confirmOutcome{approved: ok, err: err}
		}()
		go func() {
			ok, err := gate.Confirm(context.Background(), req, WithDenyTracker(tracker2))
			res2Ch <- confirmOutcome{approved: ok, err: err}
		}()
		opened := <-events
		synctest.Wait()
		if err := pm.Answer(context.Background(), newConfirmSubmitRequest(opened.Form.Id, false)); err != nil {
			t.Fatalf("Answer() failed: %v", err)
		}
		res1 := <-res1Ch
		res2 := <-res2Ch
		<-events
		retryApproved, retryErr := gate.Confirm(context.Background(), req, WithDenyTracker(tracker1))

		if res1.err != nil || res1.approved {
			t.Errorf("caller 1 outcome = %+v, want (false, nil)", res1)
		}
		if res2.err != nil || res2.approved {
			t.Errorf("caller 2 outcome = %+v, want (false, nil)", res2)
		}
		if !tracker1.IsDenied("deny-key") || !tracker2.IsDenied("deny-key") {
			t.Errorf("IsDenied = (%v, %v), want (true, true)", tracker1.IsDenied("deny-key"), tracker2.IsDenied("deny-key"))
		}
		if retryApproved || retryErr != nil {
			t.Errorf("suppressed retry = (%v, %v), want (false, nil)", retryApproved, retryErr)
		}
		if store.IsApproved("deny-key") {
			t.Error("store.IsApproved(deny-key) = true after cancel, want false")
		}
	})
}

// TestConfirmationGate_ContextCancellationRefCount verifies the popup stays open until the final waiter cancels and does not mark DenyTracker.
func TestConfirmationGate_ContextCancellationRefCount(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		pm := NewPopupManager()
		events, unsub := pm.Subscribe()
		defer unsub()
		<-events
		gate := NewConfirmationGate(pm, NewApprovalStore())
		tracker := NewDenyTracker()
		ctx1, cancel1 := context.WithCancel(context.Background())
		ctx2, cancel2 := context.WithCancel(context.Background())
		req := ConfirmRequest{Key: "cancel-key", Title: "Cancel Prompt"}

		res1Ch := make(chan confirmOutcome, 1)
		res2Ch := make(chan confirmOutcome, 1)
		go func() {
			ok, err := gate.Confirm(ctx1, req, WithDenyTracker(tracker))
			res1Ch <- confirmOutcome{approved: ok, err: err}
		}()
		go func() {
			ok, err := gate.Confirm(ctx2, req, WithDenyTracker(tracker))
			res2Ch <- confirmOutcome{approved: ok, err: err}
		}()
		<-events
		synctest.Wait()

		cancel1()
		res1 := <-res1Ch
		synctest.Wait()
		stillActive := pm.GetCurrentPopup() != nil

		cancel2()
		res2 := <-res2Ch
		synctest.Wait()
		activeAfterAll := pm.GetCurrentPopup() != nil

		if res1.approved || !errors.Is(res1.err, context.Canceled) {
			t.Errorf("waiter 1 = %+v, want (false, context.Canceled)", res1)
		}
		if !stillActive {
			t.Error("popup closed while second waiter was still active")
		}
		if res2.approved || !errors.Is(res2.err, context.Canceled) {
			t.Errorf("waiter 2 = %+v, want (false, context.Canceled)", res2)
		}
		if activeAfterAll {
			t.Error("popup remained active after final waiter canceled")
		}
		if tracker.IsDenied("cancel-key") {
			t.Error("tracker.IsDenied(cancel-key) = true after context cancellation, want false")
		}
	})
}

// TestConfirmationGate_DismissChannel verifies closing dismissCh dismisses the active popup, returns (false, nil) to all waiters, and does not mark DenyTracker.
func TestConfirmationGate_DismissChannel(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		pm := NewPopupManager()
		events, unsub := pm.Subscribe()
		defer unsub()
		<-events
		gate := NewConfirmationGate(pm, NewApprovalStore())
		tracker := NewDenyTracker()
		dismissCh := make(chan struct{})
		res1Ch := make(chan confirmOutcome, 1)
		res2Ch := make(chan confirmOutcome, 1)

		go func() {
			ok, err := gate.Confirm(context.Background(), ConfirmRequest{Key: "dismiss-key", Title: "Dismiss"}, WithDismissCh(dismissCh), WithDenyTracker(tracker))
			res1Ch <- confirmOutcome{approved: ok, err: err}
		}()
		go func() {
			ok, err := gate.Confirm(context.Background(), ConfirmRequest{Key: "dismiss-key", Title: "Dismiss"}, WithDenyTracker(tracker))
			res2Ch <- confirmOutcome{approved: ok, err: err}
		}()
		<-events
		synctest.Wait()
		close(dismissCh)
		res1 := <-res1Ch
		res2 := <-res2Ch
		dismissed := <-events

		if res1.approved || res1.err != nil {
			t.Errorf("waiter 1 after dismissCh = %+v, want (false, nil)", res1)
		}
		if res2.approved || res2.err != nil {
			t.Errorf("waiter 2 after dismissCh = %+v, want (false, nil)", res2)
		}
		if dismissed.Type != PopupEventTypeDismissed {
			t.Errorf("event Type = %v, want %v", dismissed.Type, PopupEventTypeDismissed)
		}
		if tracker.IsDenied("dismiss-key") {
			t.Error("tracker.IsDenied(dismiss-key) = true after dismissCh, want false")
		}
	})
}

// TestConfirmationGate_NewCallerAfterCancelStartsFreshFlight verifies a caller arriving immediately after cancellation starts a new flight instead of joining the canceled one, and old flight cleanup does not evict the new flight.
func TestConfirmationGate_NewCallerAfterCancelStartsFreshFlight(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		pm := NewPopupManager()
		events, unsub := pm.Subscribe()
		defer unsub()
		<-events
		store := NewApprovalStore()
		gate := NewConfirmationGate(pm, store)
		req := ConfirmRequest{Key: "reopen-key", Title: "Reopen Prompt"}

		ctx1, cancel1 := context.WithCancel(context.Background())
		res1Ch := make(chan confirmOutcome, 1)
		go func() {
			ok, err := gate.Confirm(ctx1, req)
			res1Ch <- confirmOutcome{approved: ok, err: err}
		}()
		<-events
		synctest.Wait()

		cancel1()
		res1 := <-res1Ch
		// Start a fresh caller immediately before waiting for background cleanup of the canceled flight.
		res2Ch := make(chan confirmOutcome, 1)
		res3Ch := make(chan confirmOutcome, 1)
		go func() {
			ok, err := gate.Confirm(context.Background(), req)
			res2Ch <- confirmOutcome{approved: ok, err: err}
		}()
		synctest.Wait()
		// A third caller must join flight 2 (proving flight 1 cleanup did not evict flight 2 from inflight).
		go func() {
			ok, err := gate.Confirm(context.Background(), req)
			res3Ch <- confirmOutcome{approved: ok, err: err}
		}()
		synctest.Wait()
		var reopened *apiv1.PopupForm
		for reopened == nil {
			ev := <-events
			if ev.Type == PopupEventTypeOpened {
				reopened = ev.Form
			}
		}
		if err := pm.Answer(context.Background(), newConfirmSubmitRequest(reopened.Id, true)); err != nil {
			t.Fatalf("Answer() failed: %v", err)
		}
		res2 := <-res2Ch
		res3 := <-res3Ch

		if res1.approved || !errors.Is(res1.err, context.Canceled) {
			t.Errorf("canceled caller = %+v, want (false, context.Canceled)", res1)
		}
		if res2.err != nil || !res2.approved {
			t.Errorf("fresh caller 2 outcome = %+v, want (true, nil)", res2)
		}
		if res3.err != nil || !res3.approved {
			t.Errorf("fresh caller 3 outcome = %+v, want (true, nil)", res3)
		}
		if !store.IsApproved("reopen-key") {
			t.Error("store.IsApproved(reopen-key) = false, want true")
		}
	})
}

// TestConfirmationGate_ConcurrentRaceSafety verifies concurrent confirm callers racing with answering remain free of data races.
func TestConfirmationGate_ConcurrentRaceSafety(t *testing.T) {
	t.Parallel()
	workers := 16
	if testing.Short() {
		workers = 4
	}
	pm := NewPopupManager()
	events, unsub := pm.Subscribe()
	defer unsub()
	<-events
	store := NewApprovalStore()
	gate := NewConfirmationGate(pm, store)
	req := ConfirmRequest{Key: "race-key", Title: "Race Prompt"}

	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			_, _ = gate.Confirm(context.Background(), req)
		}()
	}
	go func() {
		for ev := range events {
			if ev.Type == PopupEventTypeOpened && ev.Form != nil {
				_ = pm.Answer(context.Background(), newConfirmSubmitRequest(ev.Form.Id, true))
			}
		}
	}()
	wg.Wait()

	if !store.IsApproved("race-key") {
		t.Error("store.IsApproved(race-key) = false after concurrent confirmations, want true")
	}
}

// TestConfirmationGate_InteractiveWithoutStreamingSubscriber verifies Confirm displays and resolves a confirmation popup even when no streaming subscriber is registered.
func TestConfirmationGate_InteractiveWithoutStreamingSubscriber(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		pm := NewPopupManager()
		store := NewApprovalStore()
		gate := NewConfirmationGate(pm, store)
		req := ConfirmRequest{
			Key:          "poll-key",
			Title:        "Poll Prompt",
			Description:  "Confirm without streaming subscriber.",
			ConfirmLabel: "Approve",
			CancelLabel:  "Decline",
		}
		wantPopup := &apiv1.PopupForm{
			Title:       proto.String("Poll Prompt"),
			Description: proto.String("Confirm without streaming subscriber."),
			Payload: &apiv1.PopupForm_Confirm{
				Confirm: &apiv1.ConfirmPopupPayload{
					ConfirmLabel: proto.String("Approve"),
					CancelLabel:  proto.String("Decline"),
				},
			},
		}
		resCh := make(chan confirmOutcome, 1)

		go func() {
			ok, err := gate.Confirm(context.Background(), req)
			resCh <- confirmOutcome{approved: ok, err: err}
		}()
		synctest.Wait()
		active := pm.GetCurrentPopup()
		if active == nil {
			t.Fatal("GetCurrentPopup() = nil without streaming subscriber, want active popup")
		}
		if err := pm.Answer(context.Background(), newConfirmSubmitRequest(active.Id, true)); err != nil {
			t.Fatalf("Answer() failed: %v", err)
		}
		res := <-resCh
		after := pm.GetCurrentPopup()

		if diff := cmp.Diff(wantPopup, active, protocmp.Transform(), protocmp.IgnoreFields(&apiv1.PopupForm{}, "id")); diff != "" {
			t.Errorf("GetCurrentPopup() mismatch (-want +got):\n%s", diff)
		}
		if res.err != nil {
			t.Errorf("Confirm() error = %v, want nil", res.err)
		}
		if !res.approved {
			t.Error("Confirm() approved = false, want true")
		}
		if !store.IsApproved(req.Key) {
			t.Errorf("store.IsApproved(%q) = false, want true", req.Key)
		}
		if after != nil {
			t.Errorf("GetCurrentPopup() after Answer = %v, want nil", after)
		}
	})
}

func newConfirmSubmitRequest(id *string, confirmed bool) *apiv1.SubmitPopupAnswerRequest {
	return &apiv1.SubmitPopupAnswerRequest{
		Id: id,
		Payload: &apiv1.SubmitPopupAnswerRequest_Confirm{
			Confirm: &apiv1.ConfirmPopupAnswer{
				Confirmed: proto.Bool(confirmed),
			},
		},
	}
}
