// Copyright 2024 Google LLC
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
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/testing/protocmp"

	apiv1 "github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1"
)

var _ PopupForm = (*testPopupForm)(nil)

type testPopupForm struct {
	title          string
	answerErr      error
	failNextAnswer atomic.Bool
	onBuild        func(id string)
	onAnswer       func(req *apiv1.SubmitPopupAnswerRequest)
}

type showPopupResult struct {
	value string
	err   error
}

// TestPopupManager verifies core popup lifecycle, validation, answering, dismissal, subscription, and serialization behaviors.
func TestPopupManager(t *testing.T) {
	ctx := context.Background()

	// Returns nil when no popup has been shown yet.
	t.Run("GetCurrentPopup returns nil when no popup shown", func(t *testing.T) {
		pm := NewPopupManager()

		cp := pm.GetCurrentPopup()

		if cp != nil {
			t.Errorf("GetCurrentPopup() = %v, want nil", cp)
		}
	})

	// Exposes the active popup proto via GetCurrentPopup, returns the submitted answer, and clears active state afterward.
	t.Run("ShowPopupRequest must be included in the GetCurrentPopup", func(t *testing.T) {
		pm := NewPopupManager()
		activeForm, resultCh := startPopup(t, pm, &testPopupForm{})

		cp := pm.GetCurrentPopup()

		if cp == nil {
			t.Fatal("GetCurrentPopup() = nil, want non-nil popup form")
		}
		if diff := cmp.Diff(&apiv1.PopupForm{
			Id:          activeForm.Id,
			Title:       proto.String("foo"),
			Description: proto.String("baz"),
			Payload: &apiv1.PopupForm_Text{
				Text: &apiv1.TextPopupPayload{
					Placeholder: proto.String("qux"),
				},
			},
		}, cp, protocmp.Transform()); diff != "" {
			t.Errorf("GetCurrentPopup() mismatch (-want +got):\n%s", diff)
		}
		if cp.GetId() == "" {
			t.Error("GetCurrentPopup().GetId() is empty, want generated ID")
		}
		if err := pm.Answer(ctx, newTextSubmitRequest(cp.Id, "ok")); err != nil {
			t.Fatalf("Answer() unexpected error: %v", err)
		}
		got := <-resultCh
		if got.err != nil {
			t.Fatalf("ShowPopup() unexpected error: %v", got.err)
		}
		if got.value != "ok" {
			t.Errorf("ShowPopup() value = %q, want %q", got.value, "ok")
		}
		if after := pm.GetCurrentPopup(); after != nil {
			t.Errorf("GetCurrentPopup() after Answer = %v, want nil", after)
		}
	})

	// Delegates Validate to the active PopupForm for both invalid and valid inputs.
	t.Run("Validate returns the result obtained from the Validate method on PopupForm", func(t *testing.T) {
		testCases := []struct {
			name  string
			input string
			want  *apiv1.ValidatePopupAnswerResponse
		}{
			// Returns a validation error when the input violates the form rule.
			{
				name:  "invalid answer",
				input: "ng",
				want: &apiv1.ValidatePopupAnswerResponse{
					ValidationError: proto.String("answer for test popup must contain ok"),
				},
			},
			// Returns an empty validation error when the input satisfies the form rule.
			{
				name:  "valid answer",
				input: "ok",
				want: &apiv1.ValidatePopupAnswerResponse{
					ValidationError: proto.String(""),
				},
			},
		}

		for _, tc := range testCases {
			// Validates the table case input against the active popup and finishes by submitting a valid answer.
			t.Run(tc.name, func(t *testing.T) {
				pm := NewPopupManager()
				activeForm, resultCh := startPopup(t, pm, &testPopupForm{})

				got, err := pm.Validate(ctx, newTextValidateRequest(activeForm.Id, tc.input))

				if err != nil {
					t.Fatalf("Validate() unexpected error: %v", err)
				}
				if got.GetId() != activeForm.GetId() {
					t.Errorf("Validate() Id = %q, want %q", got.GetId(), activeForm.GetId())
				}
				if diff := cmp.Diff(tc.want, got, protocmp.Transform(), protocmp.IgnoreFields(&apiv1.ValidatePopupAnswerResponse{}, "id")); diff != "" {
					t.Errorf("Validate() mismatch (-want +got):\n%s", diff)
				}
				answerAndAwaitPopup(t, pm, activeForm.Id, "ok", resultCh)
			})
		}
	})

	// Rejects Validate with CurrentPopupIsntMatchingWithGivenId when the request targets a different popup ID.
	t.Run("Validate returns an error when it got request for non current popup", func(t *testing.T) {
		pm := NewPopupManager()
		activeForm, resultCh := startPopup(t, pm, &testPopupForm{})

		_, err := pm.Validate(ctx, newTextValidateRequest(proto.String("foo"), "ok"))

		if !errors.Is(err, CurrentPopupIsntMatchingWithGivenId) {
			t.Errorf("Validate() error = %v, want %v", err, CurrentPopupIsntMatchingWithGivenId)
		}
		answerAndAwaitPopup(t, pm, activeForm.Id, "ok", resultCh)
	})

	// Rejects Answer with CurrentPopupIsntMatchingWithGivenId when the request targets a different popup ID.
	t.Run("Answer returns an error when it got a request for non current popup", func(t *testing.T) {
		pm := NewPopupManager()
		activeForm, resultCh := startPopup(t, pm, &testPopupForm{})

		err := pm.Answer(ctx, newTextSubmitRequest(proto.String("foo"), "ok"))

		if !errors.Is(err, CurrentPopupIsntMatchingWithGivenId) {
			t.Errorf("Answer() error = %v, want %v", err, CurrentPopupIsntMatchingWithGivenId)
		}
		answerAndAwaitPopup(t, pm, activeForm.Id, "ok", resultCh)
	})

	// Delivers initial dismissed, opened, and dismissed lifecycle events across ShowPopup and Answer.
	t.Run("Subscribe receives events for open and dismissed", func(t *testing.T) {
		pm := NewPopupManager()
		events, unsubscribe := pm.Subscribe()
		defer unsubscribe()
		ev0 := <-events
		if ev0.Type != PopupEventTypeDismissed {
			t.Errorf("initial event Type = %v, want %v", ev0.Type, PopupEventTypeDismissed)
		}

		resultCh := make(chan showPopupResult, 1)
		go func() {
			val, err := pm.ShowPopup(&testPopupForm{})
			resultCh <- showPopupResult{value: val, err: err}
		}()

		ev1 := <-events
		if ev1.Type != PopupEventTypeOpened {
			t.Fatalf("open event Type = %v, want %v", ev1.Type, PopupEventTypeOpened)
		}
		if ev1.Form == nil || ev1.Form.GetTitle() != "foo" {
			t.Fatalf("open event Form = %+v, want title foo", ev1.Form)
		}
		if err := pm.Answer(ctx, newTextSubmitRequest(ev1.Form.Id, "ok")); err != nil {
			t.Fatalf("Answer() unexpected error: %v", err)
		}
		ev2 := <-events
		if ev2.Type != PopupEventTypeDismissed {
			t.Errorf("dismiss event Type = %v, want %v", ev2.Type, PopupEventTypeDismissed)
		}
		if showRes := <-resultCh; showRes.err != nil || showRes.value != "ok" {
			t.Errorf("ShowPopup() = (%q, %v), want (%q, nil)", showRes.value, showRes.err, "ok")
		}
	})

	// Emits a dismissed event and unblocks ShowPopup with an empty result when DismissActivePopup is called.
	t.Run("DismissActivePopup dismisses the current popup", func(t *testing.T) {
		pm := NewPopupManager()
		events, unsubscribe := pm.Subscribe()
		defer unsubscribe()
		ev0 := <-events
		if ev0.Type != PopupEventTypeDismissed {
			t.Errorf("initial event Type = %v, want %v", ev0.Type, PopupEventTypeDismissed)
		}

		resultCh := make(chan showPopupResult, 1)
		go func() {
			val, err := pm.ShowPopup(&testPopupForm{})
			resultCh <- showPopupResult{value: val, err: err}
		}()

		ev1 := <-events
		if ev1.Type != PopupEventTypeOpened || ev1.Form == nil {
			t.Fatalf("open event = %+v, want opened with non-nil Form", ev1)
		}
		if err := pm.DismissActivePopup(ev1.Form.GetId()); err != nil {
			t.Fatalf("DismissActivePopup() unexpected error: %v", err)
		}
		ev2 := <-events
		if ev2.Type != PopupEventTypeDismissed {
			t.Errorf("dismiss event Type = %v, want %v", ev2.Type, PopupEventTypeDismissed)
		}
		if showRes := <-resultCh; showRes.err != nil || showRes.value != "" {
			t.Errorf("ShowPopup() = (%q, %v), want (%q, nil)", showRes.value, showRes.err, "")
		}
	})

	// Emits an initial snapshot event matching whether a popup is currently inactive or active.
	t.Run("Subscribe emits initial event based on active popup state", func(t *testing.T) {
		testCases := []struct {
			name      string
			withPopup bool
			want      PopupEvent
		}{
			// Emits PopupEventTypeDismissed immediately when no popup is active.
			{
				name: "inactive popup",
				want: PopupEvent{
					Type: PopupEventTypeDismissed,
				},
			},
			// Emits PopupEventTypeOpened with the active popup definition when a popup is already active.
			{
				name:      "active popup",
				withPopup: true,
				want: PopupEvent{
					Type: PopupEventTypeOpened,
					Form: &apiv1.PopupForm{
						Title:       proto.String("foo"),
						Description: proto.String("baz"),
						Payload: &apiv1.PopupForm_Text{
							Text: &apiv1.TextPopupPayload{
								Placeholder: proto.String("qux"),
							},
						},
					},
				},
			},
		}

		for _, tc := range testCases {
			// Subscribes in the configured popup state and checks the initial snapshot event.
			t.Run(tc.name, func(t *testing.T) {
				pm := NewPopupManager()
				var activeForm *apiv1.PopupForm
				var resultCh <-chan showPopupResult
				if tc.withPopup {
					activeForm, resultCh = startPopup(t, pm, &testPopupForm{})
				}

				events, unsubscribe := pm.Subscribe()
				defer unsubscribe()
				got := <-events

				if diff := cmp.Diff(tc.want, got, protocmp.Transform(), protocmp.IgnoreFields(&apiv1.PopupForm{}, "id")); diff != "" {
					t.Errorf("initial event mismatch (-want +got):\n%s", diff)
				}
				if activeForm != nil {
					if got.Form.GetId() != activeForm.GetId() {
						t.Errorf("initial event Form.GetId() = %q, want %q", got.Form.GetId(), activeForm.GetId())
					}
					if err := pm.DismissActivePopup(activeForm.GetId()); err != nil {
						t.Fatalf("DismissActivePopup() unexpected error: %v", err)
					}
					if showRes := <-resultCh; showRes.err != nil {
						t.Errorf("ShowPopup() unexpected error: %v", showRes.err)
					}
				}
			})
		}
	})

	// Closes the channel once on repeated unsubscribe calls and unregisters the subscriber from subsequent broadcasts.
	t.Run("Subscribe unsubscribe is idempotent", func(t *testing.T) {
		pm := NewPopupManager()
		events, unsubscribe := pm.Subscribe()
		<-events

		unsubscribe()
		unsubscribe()

		select {
		case ev, ok := <-events:
			if ok {
				t.Errorf("received unexpected event after unsubscribe: %+v", ev)
			}
		default:
			t.Error("events channel remained open after unsubscribe")
		}
		activeForm, resultCh := startPopup(t, pm, &testPopupForm{})
		if err := pm.DismissActivePopup(activeForm.GetId()); err != nil {
			t.Fatalf("DismissActivePopup() unexpected error: %v", err)
		}
		if showRes := <-resultCh; showRes.err != nil || showRes.value != "" {
			t.Errorf("ShowPopup() = (%q, %v), want (%q, nil)", showRes.value, showRes.err, "")
		}
		if active := pm.GetCurrentPopup(); active != nil {
			t.Errorf("GetCurrentPopup() after dismiss = %v, want nil", active)
		}
	})

	// Serializes concurrent ShowPopup calls so the second popup opens only after the first completes.
	t.Run("ShowPopup serializes concurrent calls", func(t *testing.T) {
		pm := NewPopupManager()
		events, unsubscribe := pm.Subscribe()
		defer unsubscribe()
		<-events
		res1Ch := make(chan showPopupResult, 1)
		res2Ch := make(chan showPopupResult, 1)
		go func() {
			val, err := pm.ShowPopup(&testPopupForm{title: "first"})
			res1Ch <- showPopupResult{value: val, err: err}
		}()

		ev1 := <-events
		started2 := make(chan struct{})
		go func() {
			close(started2)
			val, err := pm.ShowPopup(&testPopupForm{title: "second"})
			res2Ch <- showPopupResult{value: val, err: err}
		}()
		<-started2
		if err := pm.Answer(ctx, newTextSubmitRequest(ev1.Form.Id, "ans1")); err != nil {
			t.Fatalf("Answer() popup 1 unexpected error: %v", err)
		}
		evDismiss1 := <-events
		res1 := <-res1Ch
		ev2 := <-events
		if err := pm.Answer(ctx, newTextSubmitRequest(ev2.Form.Id, "ans2")); err != nil {
			t.Fatalf("Answer() popup 2 unexpected error: %v", err)
		}
		evDismiss2 := <-events
		res2 := <-res2Ch

		if res1.err != nil || res2.err != nil {
			t.Fatalf("ShowPopup() errors = (%v, %v), want (nil, nil)", res1.err, res2.err)
		}
		gotTypes := []PopupEventType{ev1.Type, evDismiss1.Type, ev2.Type, evDismiss2.Type}
		wantTypes := []PopupEventType{PopupEventTypeOpened, PopupEventTypeDismissed, PopupEventTypeOpened, PopupEventTypeDismissed}
		if diff := cmp.Diff(wantTypes, gotTypes); diff != "" {
			t.Errorf("event sequence mismatch (-want +got):\n%s", diff)
		}
		gotPairs := []string{ev1.Form.GetTitle() + ":" + res1.value, ev2.Form.GetTitle() + ":" + res2.value}
		if diff := cmp.Diff([]string{"first:ans1", "second:ans2"}, gotPairs); diff != "" {
			t.Errorf("ShowPopup sequence mismatch (-want +got):\n%s", diff)
		}
		if active := pm.GetCurrentPopup(); active != nil {
			t.Errorf("GetCurrentPopup() after completion = %v, want nil", active)
		}
	})
}

// TestPopupManager_NoCurrentPopup verifies that operations requiring an active popup return NoCurrentPopup when idle.
func TestPopupManager_NoCurrentPopup(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	testCases := []struct {
		name string
		call func(pm *PopupManager) error
	}{
		// Returns NoCurrentPopup when Validate is invoked with no active popup.
		{
			name: "Validate",
			call: func(pm *PopupManager) error {
				_, err := pm.Validate(ctx, newTextValidateRequest(proto.String("popup-1"), "ok"))
				return err
			},
		},
		// Returns NoCurrentPopup when Answer is invoked with no active popup.
		{
			name: "Answer",
			call: func(pm *PopupManager) error {
				return pm.Answer(ctx, newTextSubmitRequest(proto.String("popup-1"), "ok"))
			},
		},
		// Returns NoCurrentPopup when DismissActivePopup is invoked with no active popup.
		{
			name: "DismissActivePopup",
			call: func(pm *PopupManager) error {
				return pm.DismissActivePopup("popup-1")
			},
		},
	}

	for _, tc := range testCases {
		// Invokes the operation on an idle PopupManager and checks for NoCurrentPopup.
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pm := NewPopupManager()

			err := tc.call(pm)

			if !errors.Is(err, NoCurrentPopup) {
				t.Errorf("%s() error = %v, want %v", tc.name, err, NoCurrentPopup)
			}
		})
	}
}

// TestPopupManager_DismissActivePopupMismatch verifies that DismissActivePopup rejects mismatched IDs without clearing the active popup.
func TestPopupManager_DismissActivePopupMismatch(t *testing.T) {
	t.Parallel()
	pm := NewPopupManager()
	activeForm, resultCh := startPopup(t, pm, &testPopupForm{})

	err := pm.DismissActivePopup("wrong-id")

	if !errors.Is(err, CurrentPopupIsntMatchingWithGivenId) {
		t.Errorf("DismissActivePopup() error = %v, want %v", err, CurrentPopupIsntMatchingWithGivenId)
	}
	if pm.GetCurrentPopup() == nil {
		t.Fatal("GetCurrentPopup() = nil after mismatched DismissActivePopup, want active popup")
	}
	if err := pm.DismissActivePopup(activeForm.GetId()); err != nil {
		t.Fatalf("cleanup DismissActivePopup() error: %v", err)
	}
	if showRes := <-resultCh; showRes.err != nil || showRes.value != "" {
		t.Errorf("ShowPopup() = (%q, %v), want (%q, nil)", showRes.value, showRes.err, "")
	}
}

// TestPopupManager_DismissActivePopupClearsPriorResult verifies that dismissing a popup after an earlier answered popup returns an empty string.
func TestPopupManager_DismissActivePopupClearsPriorResult(t *testing.T) {
	t.Parallel()
	pm := NewPopupManager()
	firstForm, firstResCh := startPopup(t, pm, &testPopupForm{title: "first"})
	answerAndAwaitPopup(t, pm, firstForm.Id, "secret", firstResCh)
	secondForm, secondResCh := startPopup(t, pm, &testPopupForm{title: "second"})

	err := pm.DismissActivePopup(secondForm.GetId())

	if err != nil {
		t.Fatalf("DismissActivePopup() unexpected error: %v", err)
	}
	if secondRes := <-secondResCh; secondRes.err != nil || secondRes.value != "" {
		t.Errorf("ShowPopup() popup 2 = (%q, %v), want (%q, nil)", secondRes.value, secondRes.err, "")
	}
	if active := pm.GetCurrentPopup(); active != nil {
		t.Errorf("GetCurrentPopup() after dismiss = %v, want nil", active)
	}
}

// TestPopupManager_AnswerFormError verifies that a form Answer error keeps the popup active and allows a subsequent valid Answer to succeed.
func TestPopupManager_AnswerFormError(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pm := NewPopupManager()
	events, unsubscribe := pm.Subscribe()
	defer unsubscribe()
	<-events
	wantErr := errors.New("submit failed")
	form := &testPopupForm{answerErr: wantErr}
	form.failNextAnswer.Store(true)
	resultCh := make(chan showPopupResult, 1)
	go func() {
		val, err := pm.ShowPopup(form)
		resultCh <- showPopupResult{value: val, err: err}
	}()
	opened := <-events

	err := pm.Answer(ctx, newTextSubmitRequest(opened.Form.Id, "bad"))

	if !errors.Is(err, wantErr) {
		t.Fatalf("Answer() error = %v, want %v", err, wantErr)
	}
	if pm.GetCurrentPopup() == nil {
		t.Fatal("GetCurrentPopup() = nil after failed Answer, want popup to remain active")
	}
	select {
	case ev := <-events:
		t.Fatalf("unexpected lifecycle event after failed Answer: %+v", ev)
	default:
	}
	answerAndAwaitPopup(t, pm, opened.Form.Id, "ok", resultCh)
}

// TestPopupManager_SubscribeZeroValue verifies that Subscribe initializes the subscriber map on a zero-value PopupManager.
func TestPopupManager_SubscribeZeroValue(t *testing.T) {
	t.Parallel()
	var pm PopupManager

	events, unsubscribe := pm.Subscribe()
	defer unsubscribe()
	got := <-events

	if got.Type != PopupEventTypeDismissed {
		t.Errorf("initial event Type = %v, want %v", got.Type, PopupEventTypeDismissed)
	}
}

// TestPopupManager_SubscribeDropsWhenBufferFull verifies that full subscriber channels drop overflow events without blocking broadcasts.
func TestPopupManager_SubscribeDropsWhenBufferFull(t *testing.T) {
	t.Parallel()
	pm := NewPopupManager()
	events, unsubscribe := pm.Subscribe()
	defer unsubscribe()

	// Broadcast enough open/dismiss pairs to exceed subscriberBufferSize while events stays unread.
	totalPopups := subscriberBufferSize/2 + 2
	for i := range totalPopups {
		activeForm, resultCh := startPopup(t, pm, &testPopupForm{})
		if err := pm.DismissActivePopup(activeForm.GetId()); err != nil {
			t.Fatalf("DismissActivePopup() iteration %d error: %v", i, err)
		}
		if showRes := <-resultCh; showRes.err != nil {
			t.Fatalf("ShowPopup() iteration %d error: %v", i, showRes.err)
		}
	}

	if gotLen := len(events); gotLen != subscriberBufferSize {
		t.Errorf("len(events) = %d, want %d", gotLen, subscriberBufferSize)
	}
}

// TestPopupManager_ConcurrentShowPopupMutualExclusion verifies mutual exclusion and exact per-popup answer delivery under concurrent ShowPopup callers.
func TestPopupManager_ConcurrentShowPopupMutualExclusion(t *testing.T) {
	t.Parallel()
	workers := 20
	if testing.Short() {
		workers = 5
	}
	ctx := context.Background()
	pm := NewPopupManager()
	events, unsubscribe := pm.Subscribe()
	defer unsubscribe()
	<-events

	var activeCount, overlapCount, buildCount atomic.Int32
	onBuild := func(string) {
		buildCount.Add(1)
		if activeCount.Add(1) > 1 {
			overlapCount.Add(1)
		}
	}
	onAnswer := func(*apiv1.SubmitPopupAnswerRequest) {
		activeCount.Add(-1)
	}

	gotResults := make([]string, workers)
	wantResults := make([]string, workers)
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := range workers {
		title := fmt.Sprintf("worker-%d", i)
		wantResults[i] = fmt.Sprintf("ans:%s:<nil>", title)
		form := &testPopupForm{title: title, onBuild: onBuild, onAnswer: onAnswer}
		go func(idx int, popupForm PopupForm) {
			defer wg.Done()
			val, err := pm.ShowPopup(popupForm)
			gotResults[idx] = fmt.Sprintf("%s:%v", val, err)
		}(i, form)
	}

	answered := 0
	for answered < workers {
		ev := <-events
		if ev.Type != PopupEventTypeOpened {
			continue
		}
		if err := pm.Answer(ctx, newTextSubmitRequest(ev.Form.Id, "ans:"+ev.Form.GetTitle())); err != nil {
			t.Fatalf("Answer() unexpected error: %v", err)
		}
		answered++
	}
	wg.Wait()

	if overlapCount.Load() != 0 {
		t.Errorf("overlapCount = %d, want 0 (mutual exclusion violated)", overlapCount.Load())
	}
	if buildCount.Load() != int32(workers) {
		t.Errorf("buildCount = %d, want %d", buildCount.Load(), workers)
	}
	if diff := cmp.Diff(wantResults, gotResults); diff != "" {
		t.Errorf("concurrent ShowPopup results mismatch (-want +got):\n%s", diff)
	}
	if active := pm.GetCurrentPopup(); active != nil {
		t.Errorf("GetCurrentPopup() after completion = %v, want nil", active)
	}
}

// TestPopupManager_HasSubscribers verifies subscriber presence tracking on zero-value and initialized managers across overlapping subscriptions and unsubscribes.
func TestPopupManager_HasSubscribers(t *testing.T) {
	t.Parallel()
	var zeroPM PopupManager
	pm := NewPopupManager()
	gotZeroInitial := zeroPM.HasSubscribers()
	gotInitial := pm.HasSubscribers()

	_, unsub1 := pm.Subscribe()
	gotAfterOne := pm.HasSubscribers()
	_, unsub2 := pm.Subscribe()
	gotAfterTwo := pm.HasSubscribers()
	unsub1()
	gotAfterUnsubOne := pm.HasSubscribers()
	unsub2()
	unsub2()
	gotAfterUnsubAll := pm.HasSubscribers()

	got := []bool{gotZeroInitial, gotInitial, gotAfterOne, gotAfterTwo, gotAfterUnsubOne, gotAfterUnsubAll}
	want := []bool{false, false, true, true, true, false}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("HasSubscribers() transitions mismatch (-want +got):\n%s", diff)
	}
}

// TestPopupManager_ShowPopupWithContext verifies pre-canceled callers, cancellation while active, cancellation while queued, and non-pollution of HasSubscribers.
func TestPopupManager_ShowPopupWithContext(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name string
		run  func(t *testing.T)
	}{
		// Returns context.Canceled immediately without registering a popup when ctx is already canceled.
		{
			name: "pre-canceled context skips display",
			run: func(t *testing.T) {
				var pm PopupManager
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				built := false
				form := &testPopupForm{onBuild: func(string) { built = true }}

				gotVal, err := pm.ShowPopupWithContext(ctx, form)

				if !errors.Is(err, context.Canceled) {
					t.Errorf("ShowPopupWithContext() error = %v, want %v", err, context.Canceled)
				}
				if gotVal != "" {
					t.Errorf("ShowPopupWithContext() value = %q, want empty", gotVal)
				}
				if built {
					t.Error("BuildProtoForm was called for a pre-canceled context")
				}
				if pm.GetCurrentPopup() != nil {
					t.Error("GetCurrentPopup() != nil after pre-canceled call")
				}
			},
		},
		// Dismisses the active popup, broadcasts a dismissed event, clears active state, and returns context.Canceled.
		{
			name: "canceling active popup dismisses and clears state",
			run: func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					pm := NewPopupManager()
					events, unsub := pm.Subscribe()
					defer unsub()
					<-events
					ctx, cancel := context.WithCancel(context.Background())
					resultCh := make(chan showPopupResult, 1)

					go func() {
						val, err := pm.ShowPopupWithContext(ctx, &testPopupForm{title: "active"})
						resultCh <- showPopupResult{value: val, err: err}
					}()
					opened := <-events
					cancel()
					got := <-resultCh
					dismissed := <-events

					if opened.Type != PopupEventTypeOpened {
						t.Errorf("first event Type = %v, want %v", opened.Type, PopupEventTypeOpened)
					}
					if dismissed.Type != PopupEventTypeDismissed {
						t.Errorf("second event Type = %v, want %v", dismissed.Type, PopupEventTypeDismissed)
					}
					if !errors.Is(got.err, context.Canceled) || got.value != "" {
						t.Errorf("ShowPopupWithContext() = (%q, %v), want (\"\", %v)", got.value, got.err, context.Canceled)
					}
					if pm.GetCurrentPopup() != nil {
						t.Error("GetCurrentPopup() != nil after cancellation")
					}
				})
			},
		},
		// Canceling a second caller queued behind an active popup aborts only the queued caller without disturbing the first popup.
		{
			name: "canceling queued caller leaves first popup active",
			run: func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					pm := NewPopupManager()
					events, unsub := pm.Subscribe()
					defer unsub()
					<-events
					firstResCh := make(chan showPopupResult, 1)
					go func() {
						val, err := pm.ShowPopupWithContext(context.Background(), &testPopupForm{title: "first"})
						firstResCh <- showPopupResult{value: val, err: err}
					}()
					opened := <-events
					ctx2, cancel2 := context.WithCancel(context.Background())
					secondBuilt := atomic.Bool{}
					secondResCh := make(chan showPopupResult, 1)

					go func() {
						val, err := pm.ShowPopupWithContext(ctx2, &testPopupForm{
							title:   "second",
							onBuild: func(string) { secondBuilt.Store(true) },
						})
						secondResCh <- showPopupResult{value: val, err: err}
					}()
					synctest.Wait()
					cancel2()
					gotSecond := <-secondResCh

					if !errors.Is(gotSecond.err, context.Canceled) || gotSecond.value != "" {
						t.Errorf("second ShowPopupWithContext() = (%q, %v), want (\"\", %v)", gotSecond.value, gotSecond.err, context.Canceled)
					}
					if secondBuilt.Load() {
						t.Error("queued popup was built despite cancellation before acquiring lock")
					}
					if active := pm.GetCurrentPopup(); active == nil || active.GetId() != opened.Form.GetId() {
						t.Errorf("GetCurrentPopup() = %v, want ID %q", active, opened.Form.GetId())
					}
					answerAndAwaitPopup(t, pm, opened.Form.Id, "ok", firstResCh)
				})
			},
		},
		// Does not register a synthetic subscriber inside ShowPopupWithContext so HasSubscribers remains false when idle.
		{
			name: "does not pollute HasSubscribers",
			run: func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					pm := NewPopupManager()
					builtCh := make(chan string, 1)
					ctx, cancel := context.WithCancel(context.Background())
					defer cancel()
					resultCh := make(chan showPopupResult, 1)

					go func() {
						val, err := pm.ShowPopupWithContext(ctx, &testPopupForm{
							onBuild: func(id string) { builtCh <- id },
						})
						resultCh <- showPopupResult{value: val, err: err}
					}()
					<-builtCh
					synctest.Wait()
					gotHasSubs := pm.HasSubscribers()
					cancel()
					<-resultCh

					if gotHasSubs {
						t.Error("HasSubscribers() = true while showing popup without external subscribers, want false")
					}
				})
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, tc.run)
	}
}

// BuildProtoForm implements PopupForm.
func (f *testPopupForm) BuildProtoForm(id string) *apiv1.PopupForm {
	if f.onBuild != nil {
		f.onBuild(id)
	}
	title := f.title
	if title == "" {
		title = "foo"
	}
	return &apiv1.PopupForm{
		Id:          proto.String(id),
		Title:       proto.String(title),
		Description: proto.String("baz"),
		Payload: &apiv1.PopupForm_Text{
			Text: &apiv1.TextPopupPayload{
				Placeholder: proto.String("qux"),
			},
		},
	}
}

// Validate implements PopupForm.
func (f *testPopupForm) Validate(_ context.Context, req *apiv1.ValidatePopupAnswerRequest) (*apiv1.ValidatePopupAnswerResponse, error) {
	errStr := ""
	if !strings.Contains(req.GetText().GetValue(), "ok") {
		errStr = "answer for test popup must contain ok"
	}
	return &apiv1.ValidatePopupAnswerResponse{
		Id:              proto.String(req.GetId()),
		ValidationError: proto.String(errStr),
	}, nil
}

// Answer implements PopupForm.
func (f *testPopupForm) Answer(_ context.Context, req *apiv1.SubmitPopupAnswerRequest) (string, error) {
	if f.onAnswer != nil {
		f.onAnswer(req)
	}
	if f.answerErr != nil && f.failNextAnswer.Swap(false) {
		return "", f.answerErr
	}
	return req.GetText().GetValue(), nil
}

func startPopup(t *testing.T, pm *PopupManager, form PopupForm) (*apiv1.PopupForm, <-chan showPopupResult) {
	t.Helper()
	events, unsubscribe := pm.Subscribe()
	defer unsubscribe()
	<-events

	resultCh := make(chan showPopupResult, 1)
	go func() {
		val, err := pm.ShowPopup(form)
		resultCh <- showPopupResult{value: val, err: err}
	}()

	opened := <-events
	if opened.Type != PopupEventTypeOpened || opened.Form == nil {
		t.Fatalf("expected opened event with form, got %+v", opened)
	}
	return opened.Form, resultCh
}

func answerAndAwaitPopup(t *testing.T, pm *PopupManager, id *string, value string, resultCh <-chan showPopupResult) {
	t.Helper()
	if err := pm.Answer(context.Background(), newTextSubmitRequest(id, value)); err != nil {
		t.Fatalf("Answer() unexpected error: %v", err)
	}
	if showRes := <-resultCh; showRes.err != nil || showRes.value != value {
		t.Fatalf("ShowPopup() = (%q, %v), want (%q, nil)", showRes.value, showRes.err, value)
	}
}

func newTextValidateRequest(id *string, value string) *apiv1.ValidatePopupAnswerRequest {
	return &apiv1.ValidatePopupAnswerRequest{
		Id: id,
		Payload: &apiv1.ValidatePopupAnswerRequest_Text{
			Text: &apiv1.TextPopupValidationRequest{Value: proto.String(value)},
		},
	}
}

func newTextSubmitRequest(id *string, value string) *apiv1.SubmitPopupAnswerRequest {
	return &apiv1.SubmitPopupAnswerRequest{
		Id: id,
		Payload: &apiv1.SubmitPopupAnswerRequest_Text{
			Text: &apiv1.TextPopupAnswer{Value: proto.String(value)},
		},
	}
}
