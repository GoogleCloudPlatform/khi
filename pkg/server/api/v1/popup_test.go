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

package apiv1

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect"
	"github.com/google/go-cmp/cmp"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/testing/protocmp"

	v1 "github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1"
	"github.com/GoogleCloudPlatform/khi/pkg/generated/api/v1/apiv1connect"
	"github.com/GoogleCloudPlatform/khi/pkg/server/popup"
)

type testForm struct {
	title string
}

func (f *testForm) BuildProtoForm(id string) *v1.PopupForm {
	return &v1.PopupForm{
		Id:          proto.String(id),
		Title:       proto.String(f.title),
		Description: proto.String("test desc"),
		Payload: &v1.PopupForm_Text{
			Text: &v1.TextPopupPayload{Placeholder: proto.String("test placeholder")},
		},
	}
}

func (f *testForm) Validate(_ context.Context, req *v1.ValidatePopupAnswerRequest) (*v1.ValidatePopupAnswerResponse, error) {
	errStr := ""
	if !strings.Contains(req.GetText().GetValue(), "valid") {
		errStr = "must contain valid"
	}
	return &v1.ValidatePopupAnswerResponse{
		Id:              proto.String(req.GetId()),
		ValidationError: proto.String(errStr),
	}, nil
}

func (f *testForm) Answer(_ context.Context, req *v1.SubmitPopupAnswerRequest) (string, error) {
	return req.GetText().GetValue(), nil
}

var _ popup.PopupForm = (*testForm)(nil)

type oauthTestForm struct {
	title string
}

func (f *oauthTestForm) BuildProtoForm(id string) *v1.PopupForm {
	return &v1.PopupForm{
		Id:          proto.String(id),
		Title:       proto.String(f.title),
		Description: proto.String("test desc"),
		Payload: &v1.PopupForm_OauthLogin{
			OauthLogin: &v1.OAuthLoginPopupPayload{AuthUrl: proto.String("http://example.com/oauth")},
		},
	}
}

func (f *oauthTestForm) Validate(_ context.Context, req *v1.ValidatePopupAnswerRequest) (*v1.ValidatePopupAnswerResponse, error) {
	return &v1.ValidatePopupAnswerResponse{
		Id: proto.String(req.GetId()),
	}, nil
}

func (f *oauthTestForm) Answer(_ context.Context, _ *v1.SubmitPopupAnswerRequest) (string, error) {
	return "", nil
}

var _ popup.PopupForm = (*oauthTestForm)(nil)

func TestPopupServer_WatchPopup(t *testing.T) {
	testCases := []struct {
		name      string
		form      popup.PopupForm
		wantPopup *v1.PopupForm
	}{
		{
			name: "text popup streamed",
			form: &testForm{title: "text popup"},
			wantPopup: &v1.PopupForm{
				Title:       proto.String("text popup"),
				Description: proto.String("test desc"),
				Payload: &v1.PopupForm_Text{
					Text: &v1.TextPopupPayload{Placeholder: proto.String("test placeholder")},
				},
			},
		},
		{
			name: "oauth login popup streamed",
			form: &oauthTestForm{title: "oauth popup"},
			wantPopup: &v1.PopupForm{
				Title:       proto.String("oauth popup"),
				Description: proto.String("test desc"),
				Payload: &v1.PopupForm_OauthLogin{
					OauthLogin: &v1.OAuthLoginPopupPayload{AuthUrl: proto.String("http://example.com/oauth")},
				},
			},
		},
		// Streams a confirmation popup with custom button labels and clears it on dismissal.
		{
			name: "confirm popup streamed",
			form: &popup.ConfirmPopupForm{
				Title:        "confirm popup",
				Description:  "confirm desc",
				ConfirmLabel: "Proceed",
				CancelLabel:  "Stop",
			},
			wantPopup: &v1.PopupForm{
				Title:       proto.String("confirm popup"),
				Description: proto.String("confirm desc"),
				Payload: &v1.PopupForm_Confirm{
					Confirm: &v1.ConfirmPopupPayload{
						ConfirmLabel: proto.String("Proceed"),
						CancelLabel:  proto.String("Stop"),
					},
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			pm := popup.NewPopupManager()
			server := NewPopupServer(pm)

			mux := http.NewServeMux()
			path, handler := apiv1connect.NewPopupServiceHandler(server)
			mux.Handle(path, handler)
			ts := httptest.NewServer(mux)
			defer ts.Close()

			client := apiv1connect.NewPopupServiceClient(ts.Client(), ts.URL)

			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()

			// Start popup before connecting stream
			go func() {
				_, _ = pm.ShowPopup(tc.form)
			}()

			time.Sleep(50 * time.Millisecond)

			// Trigger popup answer or dismissal later
			go func() {
				time.Sleep(100 * time.Millisecond)
				p := pm.GetCurrentPopup()
				if p != nil {
					_ = pm.DismissActivePopup(p.GetId())
				}
			}()

			stream, err := client.WatchPopup(ctx, connect.NewRequest(&v1.WatchPopupRequest{}))
			if err != nil {
				t.Fatalf("failed to open watch stream: %v", err)
			}

			// Expect opened event
			if !stream.Receive() {
				t.Fatalf("stream closed before receiving popup opened event: %v", stream.Err())
			}
			openedMsg := stream.Msg()
			if openedMsg.GetPopup() == nil {
				t.Fatalf("expected popup event, got %v", openedMsg)
			}
			if diff := cmp.Diff(tc.wantPopup, openedMsg.GetPopup(), protocmp.Transform(), protocmp.IgnoreFields(&v1.PopupForm{}, "id")); diff != "" {
				t.Errorf("popup mismatch (-want +got):\n%s", diff)
			}

			// Expect dismissed event
			if !stream.Receive() {
				t.Fatalf("stream closed before receiving dismissed event: %v", stream.Err())
			}
			dismissedMsg := stream.Msg()
			if !dismissedMsg.GetDismissed() {
				t.Errorf("expected dismissed event, got %v", dismissedMsg)
			}
		})
	}

	t.Run("watch popup stream with no active popup sends initial dismissed event", func(t *testing.T) {
		pm := popup.NewPopupManager()
		server := NewPopupServer(pm)

		mux := http.NewServeMux()
		path, handler := apiv1connect.NewPopupServiceHandler(server)
		mux.Handle(path, handler)
		ts := httptest.NewServer(mux)
		defer ts.Close()

		client := apiv1connect.NewPopupServiceClient(ts.Client(), ts.URL)

		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()

		stream, err := client.WatchPopup(ctx, connect.NewRequest(&v1.WatchPopupRequest{}))
		if err != nil {
			t.Fatalf("failed to open watch stream: %v", err)
		}

		if !stream.Receive() {
			t.Fatalf("stream closed before receiving initial dismissed event: %v", stream.Err())
		}
		msg := stream.Msg()
		if !msg.GetDismissed() {
			t.Errorf("expected initial dismissed event, got %v", msg)
		}
	})
}

func TestPopupServer_ValidatePopupAnswer(t *testing.T) {
	testCases := []struct {
		name       string
		inputValue string
		wantError  string
	}{
		{
			name:       "valid input",
			inputValue: "valid-cluster",
			wantError:  "",
		},
		{
			name:       "invalid input",
			inputValue: "wrong-input",
			wantError:  "must contain valid",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			pm := popup.NewPopupManager()
			server := NewPopupServer(pm)

			go func() {
				time.Sleep(200 * time.Millisecond)
				p := pm.GetCurrentPopup()
				if p != nil {
					_ = pm.DismissActivePopup(p.GetId())
				}
			}()

			go func() {
				_, _ = pm.ShowPopup(&testForm{title: "title"})
			}()

			time.Sleep(50 * time.Millisecond)
			current := pm.GetCurrentPopup()
			if current == nil {
				t.Fatal("expected active popup")
			}

			req := connect.NewRequest(&v1.ValidatePopupAnswerRequest{
				Id: current.Id,
				Payload: &v1.ValidatePopupAnswerRequest_Text{
					Text: &v1.TextPopupValidationRequest{Value: proto.String(tc.inputValue)},
				},
			})

			res, err := server.ValidatePopupAnswer(context.Background(), req)
			if err != nil {
				t.Fatalf("ValidatePopupAnswer failed: %v", err)
			}

			if diff := cmp.Diff(tc.wantError, res.Msg.GetValidationError()); diff != "" {
				t.Errorf("validation error mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestPopupServer_SubmitPopupAnswer(t *testing.T) {
	testCases := []struct {
		name       string
		inputValue string
		wantResult string
	}{
		{
			name:       "submit valid answer",
			inputValue: "valid-answer",
			wantResult: "valid-answer",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			pm := popup.NewPopupManager()
			server := NewPopupServer(pm)

			resultChan := make(chan string)
			go func() {
				res, _ := pm.ShowPopup(&testForm{title: "title"})
				resultChan <- res
			}()

			time.Sleep(50 * time.Millisecond)
			current := pm.GetCurrentPopup()
			if current == nil {
				t.Fatal("expected active popup")
			}

			req := connect.NewRequest(&v1.SubmitPopupAnswerRequest{
				Id: current.Id,
				Payload: &v1.SubmitPopupAnswerRequest_Text{
					Text: &v1.TextPopupAnswer{Value: proto.String(tc.inputValue)},
				},
			})

			_, err := server.SubmitPopupAnswer(context.Background(), req)
			if err != nil {
				t.Fatalf("SubmitPopupAnswer failed: %v", err)
			}

			select {
			case got := <-resultChan:
				if diff := cmp.Diff(tc.wantResult, got); diff != "" {
					t.Errorf("answer result mismatch (-want +got):\n%s", diff)
				}
			case <-time.After(time.Second):
				t.Fatal("timed out waiting for popup result")
			}
		})
	}
}

// TestPopupServer_SubmitPopupAnswer_Confirm verifies confirm, cancel, and mismatched-payload submissions against an active ConfirmPopupForm.
func TestPopupServer_SubmitPopupAnswer_Confirm(t *testing.T) {
	testCases := []struct {
		name       string
		buildReq   func(id *string) *v1.SubmitPopupAnswerRequest
		wantResult string
		wantCode   connect.Code
	}{
		// Accepts confirmed=true and resolves ShowPopup with confirmed.
		{
			name: "confirm accepted",
			buildReq: func(id *string) *v1.SubmitPopupAnswerRequest {
				return &v1.SubmitPopupAnswerRequest{
					Id: id,
					Payload: &v1.SubmitPopupAnswerRequest_Confirm{
						Confirm: &v1.ConfirmPopupAnswer{Confirmed: proto.Bool(true)},
					},
				}
			},
			wantResult: "confirmed",
		},
		// Accepts confirmed=false and resolves ShowPopup with canceled.
		{
			name: "confirm canceled",
			buildReq: func(id *string) *v1.SubmitPopupAnswerRequest {
				return &v1.SubmitPopupAnswerRequest{
					Id: id,
					Payload: &v1.SubmitPopupAnswerRequest_Confirm{
						Confirm: &v1.ConfirmPopupAnswer{Confirmed: proto.Bool(false)},
					},
				}
			},
			wantResult: "canceled",
		},
		// Maps a mismatched text payload to connect.CodeInvalidArgument while keeping the popup active.
		{
			name: "mismatched payload returns InvalidArgument",
			buildReq: func(id *string) *v1.SubmitPopupAnswerRequest {
				return &v1.SubmitPopupAnswerRequest{
					Id: id,
					Payload: &v1.SubmitPopupAnswerRequest_Text{
						Text: &v1.TextPopupAnswer{Value: proto.String("wrong")},
					},
				}
			},
			wantCode: connect.CodeInvalidArgument,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			pm := popup.NewPopupManager()
			events, unsub := pm.Subscribe()
			defer unsub()
			<-events
			server := NewPopupServer(pm)
			resultCh := make(chan string, 1)
			go func() {
				res, _ := pm.ShowPopup(&popup.ConfirmPopupForm{Title: "Confirm", Description: "Proceed?"})
				resultCh <- res
			}()
			opened := <-events

			_, err := server.SubmitPopupAnswer(context.Background(), connect.NewRequest(tc.buildReq(opened.Form.Id)))

			if tc.wantCode != 0 {
				if connect.CodeOf(err) != tc.wantCode {
					t.Errorf("connect.CodeOf(err) = %v, want %v (err=%v)", connect.CodeOf(err), tc.wantCode, err)
				}
				if dismissErr := pm.DismissActivePopup(opened.Form.GetId()); dismissErr != nil {
					t.Fatalf("DismissActivePopup() failed: %v", dismissErr)
				}
				<-resultCh
				return
			}
			if err != nil {
				t.Fatalf("SubmitPopupAnswer() unexpected error: %v", err)
			}
			if got := <-resultCh; got != tc.wantResult {
				t.Errorf("ShowPopup() = %q, want %q", got, tc.wantResult)
			}
		})
	}
}

func TestPopupServer_PullPopup(t *testing.T) {
	testCases := []struct {
		name      string
		form      popup.PopupForm
		wantPopup *v1.PopupForm
	}{
		{
			name: "pull active popup",
			form: &testForm{title: "Test Popup"},
			wantPopup: &v1.PopupForm{
				Title:       proto.String("Test Popup"),
				Description: proto.String("test desc"),
				Payload: &v1.PopupForm_Text{
					Text: &v1.TextPopupPayload{Placeholder: proto.String("test placeholder")},
				},
			},
		},
		{
			name:      "pull when no popup active",
			form:      nil,
			wantPopup: nil,
		},
		// Returns the active confirmation popup snapshot including custom labels.
		{
			name: "pull active confirm popup",
			form: &popup.ConfirmPopupForm{
				Title:        "Confirm Pull",
				Description:  "Confirm desc",
				ConfirmLabel: "Yes",
				CancelLabel:  "No",
			},
			wantPopup: &v1.PopupForm{
				Title:       proto.String("Confirm Pull"),
				Description: proto.String("Confirm desc"),
				Payload: &v1.PopupForm_Confirm{
					Confirm: &v1.ConfirmPopupPayload{
						ConfirmLabel: proto.String("Yes"),
						CancelLabel:  proto.String("No"),
					},
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			pm := popup.NewPopupManager()
			server := NewPopupServer(pm)

			if tc.form != nil {
				go func() {
					_, _ = pm.ShowPopup(tc.form)
				}()
				time.Sleep(50 * time.Millisecond)
			}

			req := connect.NewRequest(&v1.PullPopupRequest{})
			resp, err := server.PullPopup(context.Background(), req)
			if err != nil {
				t.Fatalf("PullPopup failed: %v", err)
			}

			if diff := cmp.Diff(tc.wantPopup, resp.Msg.Popup, protocmp.Transform(), protocmp.IgnoreFields(&v1.PopupForm{}, "id")); diff != "" {
				t.Errorf("PullPopup result mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestPopupServer_PullPopup_ConfirmationGateFlow verifies PullPopup and SubmitPopupAnswer complete a ConfirmationGate flow without WatchPopup streaming subscribers.
func TestPopupServer_PullPopup_ConfirmationGateFlow(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		pm := popup.NewPopupManager()
		store := popup.NewApprovalStore()
		gate := popup.NewConfirmationGate(pm, store)
		server := NewPopupServer(pm)
		req := popup.ConfirmRequest{
			Key:          "pull-confirm-key",
			Title:        "Confirm Pull Flow",
			Description:  "Approve via legacy polling.",
			ConfirmLabel: "Proceed",
			CancelLabel:  "Abort",
		}
		wantPopup := &v1.PopupForm{
			Title:       proto.String("Confirm Pull Flow"),
			Description: proto.String("Approve via legacy polling."),
			Payload: &v1.PopupForm_Confirm{
				Confirm: &v1.ConfirmPopupPayload{
					ConfirmLabel: proto.String("Proceed"),
					CancelLabel:  proto.String("Abort"),
				},
			},
		}
		type confirmResult struct {
			approved bool
			err      error
		}
		resCh := make(chan confirmResult, 1)

		go func() {
			approved, err := gate.Confirm(context.Background(), req)
			resCh <- confirmResult{approved: approved, err: err}
		}()
		synctest.Wait()
		openedResp, err := server.PullPopup(context.Background(), connect.NewRequest(&v1.PullPopupRequest{}))
		if err != nil {
			t.Fatalf("PullPopup() while active failed: %v", err)
		}
		if openedResp.Msg.Popup == nil {
			t.Fatal("PullPopup() Popup = nil while active, want ConfirmPopupForm")
		}
		_, err = server.SubmitPopupAnswer(context.Background(), connect.NewRequest(&v1.SubmitPopupAnswerRequest{
			Id: openedResp.Msg.Popup.Id,
			Payload: &v1.SubmitPopupAnswerRequest_Confirm{
				Confirm: &v1.ConfirmPopupAnswer{
					Confirmed: proto.Bool(true),
				},
			},
		}))
		if err != nil {
			t.Fatalf("SubmitPopupAnswer() failed: %v", err)
		}
		res := <-resCh
		dismissedResp, err := server.PullPopup(context.Background(), connect.NewRequest(&v1.PullPopupRequest{}))
		if err != nil {
			t.Fatalf("PullPopup() after submit failed: %v", err)
		}

		if diff := cmp.Diff(wantPopup, openedResp.Msg.Popup, protocmp.Transform(), protocmp.IgnoreFields(&v1.PopupForm{}, "id")); diff != "" {
			t.Errorf("PullPopup() active popup mismatch (-want +got):\n%s", diff)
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
		if dismissedResp.Msg.Popup != nil {
			t.Errorf("PullPopup() Popup after submit = %v, want nil", dismissedResp.Msg.Popup)
		}
	})
}
