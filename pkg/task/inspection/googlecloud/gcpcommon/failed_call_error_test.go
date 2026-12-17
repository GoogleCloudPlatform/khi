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

package gcpcommon

import (
	"context"
	"errors"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// TestFailedCallError verifies that the context error replaces the reported error only for a call aborted by the
// context itself.
func TestFailedCallError(t *testing.T) {
	reportedErr := errors.New("reported error")
	testCases := []struct {
		name             string
		canceled         bool
		deadlineExceeded bool
		callErr          error
		want             error
	}{
		// Keeps the reported error while the context is active, even for a Canceled status sent by the server.
		{
			name:    "active context",
			callErr: status.Error(codes.Canceled, "canceled by the server"),
			want:    reportedErr,
		},
		// Returns context.Canceled for a call that failed with the Canceled status of a canceled context.
		{
			name:     "call aborted by a canceled context",
			canceled: true,
			callErr:  status.Error(codes.Canceled, "context canceled"),
			want:     context.Canceled,
		},
		// Returns context.DeadlineExceeded for a call that failed with the DeadlineExceeded status of an expired context.
		{
			name:             "call aborted by an expired context",
			deadlineExceeded: true,
			callErr:          status.Error(codes.DeadlineExceeded, "context deadline exceeded"),
			want:             context.DeadlineExceeded,
		},
		// Keeps the reported error when the API rejected the call and the context was canceled at the same time.
		{
			name:     "API error with a canceled context",
			canceled: true,
			callErr:  status.Error(codes.PermissionDenied, "permission denied"),
			want:     reportedErr,
		},
		// Keeps the reported error when the status of the call is not the one a canceled context maps to.
		{
			name:     "deadline status with a canceled context",
			canceled: true,
			callErr:  status.Error(codes.DeadlineExceeded, "deadline exceeded on the server"),
			want:     reportedErr,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.canceled {
				cancel()
			}
			if tc.deadlineExceeded {
				var cancelDeadline context.CancelFunc
				ctx, cancelDeadline = context.WithDeadline(ctx, time.Unix(0, 0))
				defer cancelDeadline()
			}

			got := failedCallError(ctx, tc.callErr, reportedErr)

			if !errors.Is(got, tc.want) {
				t.Errorf("failedCallError() = %v, want %v", got, tc.want)
			}
		})
	}
}
