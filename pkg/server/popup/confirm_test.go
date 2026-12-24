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
	"testing"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/testing/protocmp"

	apiv1 "github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1"
)

// TestConfirmPopupForm_BuildProtoForm verifies proto form construction with omitted and custom button labels.
func TestConfirmPopupForm_BuildProtoForm(t *testing.T) {
	t.Parallel()
	testCases := []struct {
		name string
		form *ConfirmPopupForm
		id   string
		want *apiv1.PopupForm
	}{
		// Omits ConfirmLabel and CancelLabel proto fields when both struct fields are empty.
		{
			name: "empty labels stay unset",
			form: &ConfirmPopupForm{
				Title:       "Confirm Step",
				Description: "Continue running this step?",
			},
			id: "popup-1",
			want: &apiv1.PopupForm{
				Id:          proto.String("popup-1"),
				Title:       proto.String("Confirm Step"),
				Description: proto.String("Continue running this step?"),
				Payload: &apiv1.PopupForm_Confirm{
					Confirm: &apiv1.ConfirmPopupPayload{},
				},
			},
		},
		// Populates ConfirmLabel and CancelLabel proto fields when custom labels are provided.
		{
			name: "custom labels are populated",
			form: &ConfirmPopupForm{
				Title:        "Confirm Step",
				Description:  "Continue running this step?",
				ConfirmLabel: "Proceed",
				CancelLabel:  "Abort",
			},
			id: "popup-2",
			want: &apiv1.PopupForm{
				Id:          proto.String("popup-2"),
				Title:       proto.String("Confirm Step"),
				Description: proto.String("Continue running this step?"),
				Payload: &apiv1.PopupForm_Confirm{
					Confirm: &apiv1.ConfirmPopupPayload{
						ConfirmLabel: proto.String("Proceed"),
						CancelLabel:  proto.String("Abort"),
					},
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := tc.form.BuildProtoForm(tc.id)

			if diff := cmp.Diff(tc.want, got, protocmp.Transform()); diff != "" {
				t.Errorf("BuildProtoForm() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestConfirmPopupForm_Validate verifies Validate echoes the popup ID with an empty validation error.
func TestConfirmPopupForm_Validate(t *testing.T) {
	t.Parallel()
	form := &ConfirmPopupForm{Title: "Confirm"}
	req := &apiv1.ValidatePopupAnswerRequest{
		Id: proto.String("popup-42"),
	}

	got, err := form.Validate(context.Background(), req)

	if err != nil {
		t.Fatalf("Validate() unexpected error: %v", err)
	}
	want := &apiv1.ValidatePopupAnswerResponse{
		Id:              proto.String("popup-42"),
		ValidationError: proto.String(""),
	}
	if diff := cmp.Diff(want, got, protocmp.Transform()); diff != "" {
		t.Errorf("Validate() mismatch (-want +got):\n%s", diff)
	}
}

// TestConfirmPopupForm_Answer verifies confirmed, canceled, and invalid or missing answer payloads.
func TestConfirmPopupForm_Answer(t *testing.T) {
	t.Parallel()
	testCases := []struct {
		name    string
		req     *apiv1.SubmitPopupAnswerRequest
		want    string
		wantErr error
	}{
		// Returns ConfirmPopupResultConfirmed when confirmed is true.
		{
			name: "confirmed true",
			req: &apiv1.SubmitPopupAnswerRequest{
				Id: proto.String("popup-1"),
				Payload: &apiv1.SubmitPopupAnswerRequest_Confirm{
					Confirm: &apiv1.ConfirmPopupAnswer{
						Confirmed: proto.Bool(true),
					},
				},
			},
			want: "confirmed",
		},
		// Returns ConfirmPopupResultCanceled when confirmed is false.
		{
			name: "confirmed false",
			req: &apiv1.SubmitPopupAnswerRequest{
				Id: proto.String("popup-1"),
				Payload: &apiv1.SubmitPopupAnswerRequest_Confirm{
					Confirm: &apiv1.ConfirmPopupAnswer{
						Confirmed: proto.Bool(false),
					},
				},
			},
			want: "canceled",
		},
		// Returns ConfirmPopupResultCanceled when confirmed is unset on a ConfirmPopupAnswer.
		{
			name: "confirmed unset defaults to canceled",
			req: &apiv1.SubmitPopupAnswerRequest{
				Id: proto.String("popup-1"),
				Payload: &apiv1.SubmitPopupAnswerRequest_Confirm{
					Confirm: &apiv1.ConfirmPopupAnswer{},
				},
			},
			want: "canceled",
		},
		// Rejects requests with a mismatched text payload variant.
		{
			name: "mismatched text payload",
			req: &apiv1.SubmitPopupAnswerRequest{
				Id: proto.String("popup-1"),
				Payload: &apiv1.SubmitPopupAnswerRequest_Text{
					Text: &apiv1.TextPopupAnswer{
						Value: proto.String("yes"),
					},
				},
			},
			wantErr: ErrInvalidPopupAnswerPayload,
		},
		// Rejects requests with no payload set.
		{
			name: "missing payload",
			req: &apiv1.SubmitPopupAnswerRequest{
				Id: proto.String("popup-1"),
			},
			wantErr: ErrInvalidPopupAnswerPayload,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			form := &ConfirmPopupForm{Title: "Confirm"}

			got, err := form.Answer(context.Background(), tc.req)

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Answer() error = %v, want %v", err, tc.wantErr)
			}
			if got != tc.want {
				t.Errorf("Answer() = %q, want %q", got, tc.want)
			}
		})
	}
}
