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

package errorreport

import (
	"errors"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestCheckAndReportPanic verifies CheckAndReportPanic reports recovered panics to DefaultErrorReporter and re-panics with the same value.
func TestCheckAndReportPanic(t *testing.T) {
	sentinelErr := errors.New("boom error")

	testCases := []struct {
		name             string
		metadata         []metadataEntry
		panicValue       any
		shouldPanic      bool
		wantReportMsgs   []string
		wantRepanicValue any
	}{
		// Leaves DefaultErrorReporter untouched and returns normally when no panic occurs.
		{
			name:             "no panic",
			shouldPanic:      false,
			wantReportMsgs:   nil,
			wantRepanicValue: nil,
		},
		// Reports formatted string panic and re-panics with the exact string value.
		{
			name:             "string panic",
			panicValue:       "boom",
			shouldPanic:      true,
			wantReportMsgs:   []string{"panic occurred: boom"},
			wantRepanicValue: "boom",
		},
		// Reports formatted error with metadata and re-panics with the exact error value.
		{
			name: "error panic with metadata",
			metadata: []metadataEntry{
				{key: "env", value: "prod"},
			},
			panicValue:  sentinelErr,
			shouldPanic: true,
			wantReportMsgs: []string{`panic occurred: boom error
  Metadata:
    * env: prod
`},
			wantRepanicValue: sentinelErr,
		},
		// Reports formatted integer panic and re-panics with the exact integer value.
		{
			name:             "int panic",
			panicValue:       42,
			shouldPanic:      true,
			wantReportMsgs:   []string{"panic occurred: 42"},
			wantRepanicValue: 42,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			previousReporter := DefaultErrorReporter
			writer := &recordingReportWriter{}
			reporter := NewReporter(writer)
			for _, entry := range tc.metadata {
				reporter.SetMetadataEntry(entry.key, entry.value)
			}
			DefaultErrorReporter = reporter
			t.Cleanup(func() {
				DefaultErrorReporter = previousReporter
			})

			var gotRepanic any
			func() {
				defer func() {
					gotRepanic = recover()
				}()
				defer CheckAndReportPanic()
				if tc.shouldPanic {
					panic(tc.panicValue)
				}
			}()

			if gotRepanic != tc.wantRepanicValue {
				t.Errorf("re-panicked value = %#v, want %#v", gotRepanic, tc.wantRepanicValue)
			}
			var gotReportMsgs []string
			for _, report := range writer.reports {
				gotReportMsgs = append(gotReportMsgs, report.err.Error())
			}
			if diff := cmp.Diff(tc.wantReportMsgs, gotReportMsgs); diff != "" {
				t.Errorf("reported messages mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
