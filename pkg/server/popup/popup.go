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
	"sync"

	"github.com/GoogleCloudPlatform/khi/pkg/common/idgenerator"
	apiv1 "github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1"
)

const (
	// PopupEventTypeOpened indicates a new popup has been displayed or is already active upon subscribing.
	PopupEventTypeOpened PopupEventType = iota
	// PopupEventTypeDismissed indicates the active popup has been closed, answered, or is absent upon subscribing.
	PopupEventTypeDismissed
)

// subscriberBufferSize bounds each subscriber channel so broadcasts remain non-blocking.
const subscriberBufferSize = 10

var (
	// NoCurrentPopup indicates that an operation was attempted when no popup was active.
	NoCurrentPopup = errors.New("no active current popup")
	// CurrentPopupIsntMatchingWithGivenId indicates that the requested popup ID does not match the active popup.
	CurrentPopupIsntMatchingWithGivenId = errors.New("given id is not matching with the current popup")
	// Instance is the singleton instance of PopupManager.
	Instance = NewPopupManager()
)

var popupIDGenerator = idgenerator.NewPrefixIDGenerator("popup-")

// PopupForm is a polymorphic interface for backend popup implementations.
type PopupForm interface {
	// BuildProtoForm constructs the proto message for this popup with the given ID.
	BuildProtoForm(id string) *apiv1.PopupForm
	// Validate handles answer validation for this popup.
	Validate(ctx context.Context, req *apiv1.ValidatePopupAnswerRequest) (*apiv1.ValidatePopupAnswerResponse, error)
	// Answer handles answer submission and returns the resolved result string for ShowPopup.
	Answer(ctx context.Context, req *apiv1.SubmitPopupAnswerRequest) (string, error)
}

// PopupEventType represents the lifecycle state change of a popup form.
type PopupEventType int

// PopupEvent represents a popup lifecycle event delivered to subscribers.
type PopupEvent struct {
	// Type indicates whether the popup was opened or dismissed.
	Type PopupEventType
	// Form holds the active popup definition when Type is PopupEventTypeOpened.
	Form *apiv1.PopupForm
}

// PopupManager manages interactive popup forms displayed to the user on the frontend.
type PopupManager struct {
	mu           sync.Mutex
	showPopupMu  sync.Mutex
	popupWaiter  chan string
	currentProto *apiv1.PopupForm
	currentForm  PopupForm
	subscribers  map[chan PopupEvent]struct{}
}

// NewPopupManager creates an initialized instance of PopupManager.
func NewPopupManager() *PopupManager {
	return &PopupManager{
		subscribers: make(map[chan PopupEvent]struct{}),
	}
}

// Subscribe registers a listener for popup lifecycle events and emits an initial snapshot event.
// Events are dropped without blocking when a subscriber channel buffer is full, and the returned unsubscribe function is idempotent.
func (p *PopupManager) Subscribe() (<-chan PopupEvent, func()) {
	p.mu.Lock()
	defer p.mu.Unlock()

	events := make(chan PopupEvent, subscriberBufferSize)
	if p.subscribers == nil {
		p.subscribers = make(map[chan PopupEvent]struct{})
	}
	p.subscribers[events] = struct{}{}

	if p.currentProto != nil {
		events <- PopupEvent{
			Type: PopupEventTypeOpened,
			Form: p.currentProto,
		}
	} else {
		events <- PopupEvent{
			Type: PopupEventTypeDismissed,
		}
	}

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			p.mu.Lock()
			defer p.mu.Unlock()
			delete(p.subscribers, events)
			close(events)
		})
	}
	return events, unsubscribe
}

// ShowPopup displays the popup on the frontend and blocks until it is answered or dismissed.
// Concurrent calls are serialized; it returns the resolved result from Answer or an empty string when dismissed via DismissActivePopup.
func (p *PopupManager) ShowPopup(form PopupForm) (string, error) {
	if form == nil {
		return "", errors.New("popup form must not be nil")
	}

	p.showPopupMu.Lock()
	defer p.showPopupMu.Unlock()

	id := popupIDGenerator.Generate()
	protoForm := form.BuildProtoForm(id)
	if protoForm == nil {
		return "", errors.New("popup form returned nil proto")
	}

	// Per-call buffered waiter prevents stale results from leaking across popups.
	waiter := make(chan string, 1)

	p.mu.Lock()
	p.currentForm = form
	p.currentProto = protoForm
	p.popupWaiter = waiter
	p.broadcastLocked(PopupEvent{
		Type: PopupEventTypeOpened,
		Form: p.currentProto,
	})
	p.mu.Unlock()

	result := <-waiter
	return result, nil
}

// GetCurrentPopup returns the currently active popup proto for the frontend, or nil if no popup is active.
func (p *PopupManager) GetCurrentPopup() *apiv1.PopupForm {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.currentProto
}

// Validate checks the submitted input against the currently active popup.
// It invokes PopupForm.Validate while holding p.mu, so implementations must not re-enter PopupManager.
func (p *PopupManager) Validate(ctx context.Context, request *apiv1.ValidatePopupAnswerRequest) (*apiv1.ValidatePopupAnswerResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.currentProto == nil || p.currentForm == nil {
		return nil, NoCurrentPopup
	}
	if p.currentProto.GetId() != request.GetId() {
		return nil, CurrentPopupIsntMatchingWithGivenId
	}
	return p.currentForm.Validate(ctx, request)
}

// Answer processes the finalized answer for the active popup and unblocks ShowPopup on success.
// It invokes PopupForm.Answer while holding p.mu, so implementations must not re-enter PopupManager.
func (p *PopupManager) Answer(ctx context.Context, request *apiv1.SubmitPopupAnswerRequest) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.currentProto == nil || p.currentForm == nil {
		return NoCurrentPopup
	}
	if p.currentProto.GetId() != request.GetId() {
		return CurrentPopupIsntMatchingWithGivenId
	}
	result, err := p.currentForm.Answer(ctx, request)
	if err != nil {
		return err
	}
	p.currentForm = nil
	p.currentProto = nil
	if p.popupWaiter != nil {
		p.popupWaiter <- result
		close(p.popupWaiter)
		p.popupWaiter = nil
	}
	p.broadcastLocked(PopupEvent{
		Type: PopupEventTypeDismissed,
	})
	return nil
}

// DismissActivePopup dismisses the active popup from the server side without waiting for user submission.
func (p *PopupManager) DismissActivePopup(id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.currentProto == nil || p.currentForm == nil {
		return NoCurrentPopup
	}
	if p.currentProto.GetId() != id {
		return CurrentPopupIsntMatchingWithGivenId
	}
	p.currentForm = nil
	p.currentProto = nil
	if p.popupWaiter != nil {
		close(p.popupWaiter)
		p.popupWaiter = nil
	}
	p.broadcastLocked(PopupEvent{
		Type: PopupEventTypeDismissed,
	})
	return nil
}

// broadcastLocked delivers event to all subscribers without blocking on full channels.
// Callers must hold p.mu.
func (p *PopupManager) broadcastLocked(event PopupEvent) {
	for events := range p.subscribers {
		select {
		case events <- event:
		default:
		}
	}
}
