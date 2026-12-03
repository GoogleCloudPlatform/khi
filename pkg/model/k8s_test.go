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

package model

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

// TestK8sResourceStatusCondition_ToMap verifies converting condition fields into a string-keyed map.
func TestK8sResourceStatusCondition_ToMap(t *testing.T) {
	testCases := []struct {
		name      string
		condition K8sResourceStatusCondition
		want      map[string]any
	}{
		// All seven non-empty fields are mapped to their corresponding keys.
		{
			name: "all fields populated",
			condition: K8sResourceStatusCondition{
				Type:               "Ready",
				LastTransitionTime: "2024-01-01T00:00:00Z",
				LastHeartbeatTime:  "2024-01-01T00:01:00Z",
				LastProbeTime:      "2024-01-01T00:02:00Z",
				Message:            "containers with unready status",
				Status:             "False",
				Reason:             "ContainersNotReady",
			},
			want: map[string]any{
				"type":               "Ready",
				"lastTransitionTime": "2024-01-01T00:00:00Z",
				"lastHeartbeatTime":  "2024-01-01T00:01:00Z",
				"lastProbeTime":      "2024-01-01T00:02:00Z",
				"message":            "containers with unready status",
				"status":             "False",
				"reason":             "ContainersNotReady",
			},
		},
		// Empty condition returns a non-nil empty map.
		{
			name:      "empty condition",
			condition: K8sResourceStatusCondition{},
			want:      map[string]any{},
		},
		// Empty optional fields are omitted while populated fields are preserved.
		{
			name: "partial fields populated",
			condition: K8sResourceStatusCondition{
				Type:               "Initialized",
				Status:             "True",
				LastTransitionTime: "2024-01-01T00:00:00Z",
			},
			want: map[string]any{
				"type":               "Initialized",
				"status":             "True",
				"lastTransitionTime": "2024-01-01T00:00:00Z",
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.condition.ToMap()

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("ToMap() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestK8sResourceStatusCondition_ProbeLikeTime verifies probe timestamp parsing, fallback, and error wrapping.
func TestK8sResourceStatusCondition_ProbeLikeTime(t *testing.T) {
	testCases := []struct {
		name          string
		condition     K8sResourceStatusCondition
		want          time.Time
		wantErr       bool
		wantErrSubstr string
		wantParseErr  bool
	}{
		// LastProbeTime alone parses cleanly as RFC3339.
		{
			name: "lastProbeTime only",
			condition: K8sResourceStatusCondition{
				LastProbeTime: "2024-01-02T03:04:05Z",
			},
			want: time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC),
		},
		// Empty LastProbeTime falls back to parsing LastHeartbeatTime.
		{
			name: "fallback to lastHeartbeatTime",
			condition: K8sResourceStatusCondition{
				LastHeartbeatTime: "2024-01-02T04:05:06Z",
			},
			want: time.Date(2024, 1, 2, 4, 5, 6, 0, time.UTC),
		},
		// LastProbeTime takes precedence when both LastProbeTime and LastHeartbeatTime are set.
		{
			name: "lastProbeTime precedence over lastHeartbeatTime",
			condition: K8sResourceStatusCondition{
				LastProbeTime:     "2024-01-02T03:04:05Z",
				LastHeartbeatTime: "2024-01-02T04:05:06Z",
			},
			want: time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC),
		},
		// Fractional seconds in RFC3339 timestamps parse accurately.
		{
			name: "fractional seconds under RFC3339",
			condition: K8sResourceStatusCondition{
				LastProbeTime: "2024-01-02T03:04:05.123456789Z",
			},
			want: time.Date(2024, 1, 2, 3, 4, 5, 123456789, time.UTC),
		},
		// Malformed LastProbeTime returns a wrapped *time.ParseError without falling back to valid LastHeartbeatTime.
		{
			name: "malformed lastProbeTime does not fall back",
			condition: K8sResourceStatusCondition{
				LastProbeTime:     "not-a-timestamp",
				LastHeartbeatTime: "2024-01-02T04:05:06Z",
			},
			wantErr:       true,
			wantErrSubstr: "lastProbeTime",
			wantParseErr:  true,
		},
		// Malformed LastHeartbeatTime with empty LastProbeTime returns a wrapped *time.ParseError.
		{
			name: "malformed lastHeartbeatTime",
			condition: K8sResourceStatusCondition{
				LastHeartbeatTime: "not-a-timestamp",
			},
			wantErr:       true,
			wantErrSubstr: "lastHeartbeatTime",
			wantParseErr:  true,
		},
		// Empty LastProbeTime and LastHeartbeatTime return an error and zero time.
		{
			name:          "both empty",
			condition:     K8sResourceStatusCondition{},
			wantErr:       true,
			wantErrSubstr: "both empty",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.condition.ProbeLikeTime()

			if (err != nil) != tc.wantErr {
				t.Fatalf("ProbeLikeTime() error = %v, wantErr = %v", err, tc.wantErr)
			}
			if tc.wantErrSubstr != "" && !strings.Contains(err.Error(), tc.wantErrSubstr) {
				t.Errorf("ProbeLikeTime() error = %q, want substring %q", err.Error(), tc.wantErrSubstr)
			}
			var parseErr *time.ParseError
			if gotParseErr := errors.As(err, &parseErr); gotParseErr != tc.wantParseErr {
				t.Errorf("errors.As(*time.ParseError) = %v, want %v (err: %v)", gotParseErr, tc.wantParseErr, err)
			}
			if !got.Equal(tc.want) {
				t.Errorf("ProbeLikeTime() = %v, want %v", got, tc.want)
			}
		})
	}
}
