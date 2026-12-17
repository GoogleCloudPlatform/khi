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

	"google.golang.org/grpc/status"
)

// failedCallError returns the error to report for a Google Cloud API call that failed with callErr.
// It returns the error of ctx when the call was aborted by ctx, which surfaces as the gRPC status that the context
// error maps to. Otherwise it returns reportedErr, the form of callErr prepared for the caller, so a cancellation
// that merely coincides with the failure never hides the error reported by the API.
func failedCallError(ctx context.Context, callErr error, reportedErr error) error {
	if ctxErr := ctx.Err(); ctxErr != nil && status.Code(callErr) == status.FromContextError(ctxErr).Code() {
		return ctxErr
	}
	return reportedErr
}
