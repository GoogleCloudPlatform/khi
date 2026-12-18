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

package k8saudit

import (
	"testing"

	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
)

// TestTimelineTypeDefaultCollapsed verifies the v6 style wire contract that container timelines default to collapsed while sibling timeline types remain expanded.
func TestTimelineTypeDefaultCollapsed(t *testing.T) {
	testCases := []struct {
		name         string
		timelineType *pb.TimelineType
		want         bool
	}{
		// Marks container timelines as collapsed by default to hide nested child rows on initial load.
		{
			name:         "container",
			timelineType: TimelineTypeContainer,
			want:         true,
		},
		// Keeps pod phase timelines expanded by default.
		{
			name:         "pod phase",
			timelineType: TimelineTypePodPhase,
			want:         false,
		},
		// Keeps interactive session timelines expanded by default.
		{
			name:         "session",
			timelineType: TimelineTypeSession,
			want:         false,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.timelineType.GetDefaultCollapsed()

			if got != tc.want {
				t.Errorf("%s.GetDefaultCollapsed() = %v, want %v", tc.name, got, tc.want)
			}
		})
	}
}
