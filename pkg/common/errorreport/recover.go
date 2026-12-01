// Copyright 2025 Google LLC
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

package errorreport

import (
	"context"
	"fmt"
)

// CheckAndReportPanic recovers any panic value, reports it via DefaultErrorReporter, and re-panics with the same value.
// Callers must invoke this function directly with defer.
func CheckAndReportPanic() {
	if recovered := recover(); recovered != nil {
		err := fmt.Errorf("panic occurred: %v", recovered)
		DefaultErrorReporter.ReportSync(context.Background(), err)
		panic(recovered)
	}
}
