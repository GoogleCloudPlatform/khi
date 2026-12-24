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

	"google.golang.org/protobuf/proto"

	apiv1 "github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1"
)

const (
	// ConfirmPopupResultConfirmed is returned by ConfirmPopupForm.Answer when the user confirms the prompt.
	ConfirmPopupResultConfirmed = "confirmed"
	// ConfirmPopupResultCanceled is returned by ConfirmPopupForm.Answer when the user cancels the prompt.
	ConfirmPopupResultCanceled = "canceled"
)

var (
	// ErrInvalidPopupAnswerPayload indicates that a submitted popup answer does not carry the expected payload variant.
	ErrInvalidPopupAnswerPayload = errors.New("invalid popup answer payload")

	_ PopupForm = (*ConfirmPopupForm)(nil)
)

// ConfirmPopupForm represents a two-button confirmation dialog shown by PopupManager.
type ConfirmPopupForm struct {
	// Title is displayed on the popup header.
	Title string
	// Description provides context or instructions inside the popup body.
	Description string
	// ConfirmLabel overrides the default confirm button label when non-empty.
	ConfirmLabel string
	// CancelLabel overrides the default cancel button label when non-empty.
	CancelLabel string
}

// BuildProtoForm builds the PopupForm protobuf message carrying a ConfirmPopupPayload.
func (f *ConfirmPopupForm) BuildProtoForm(id string) *apiv1.PopupForm {
	payload := &apiv1.ConfirmPopupPayload{}
	if f.ConfirmLabel != "" {
		payload.ConfirmLabel = proto.String(f.ConfirmLabel)
	}
	if f.CancelLabel != "" {
		payload.CancelLabel = proto.String(f.CancelLabel)
	}
	return &apiv1.PopupForm{
		Id:          proto.String(id),
		Title:       proto.String(f.Title),
		Description: proto.String(f.Description),
		Payload: &apiv1.PopupForm_Confirm{
			Confirm: payload,
		},
	}
}

// Validate returns an empty validation error because confirmation popups accept only discrete button submissions.
func (f *ConfirmPopupForm) Validate(_ context.Context, req *apiv1.ValidatePopupAnswerRequest) (*apiv1.ValidatePopupAnswerResponse, error) {
	return &apiv1.ValidatePopupAnswerResponse{
		Id:              proto.String(req.GetId()),
		ValidationError: proto.String(""),
	}, nil
}

// Answer validates the submitted confirmation payload and returns ConfirmPopupResultConfirmed or ConfirmPopupResultCanceled.
func (f *ConfirmPopupForm) Answer(_ context.Context, req *apiv1.SubmitPopupAnswerRequest) (string, error) {
	confirm := req.GetConfirm()
	if confirm == nil {
		return "", ErrInvalidPopupAnswerPayload
	}
	if confirm.GetConfirmed() {
		return ConfirmPopupResultConfirmed, nil
	}
	return ConfirmPopupResultCanceled, nil
}
