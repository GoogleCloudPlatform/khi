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

package cloudlb

import (
	"testing"

	pb "github.com/GoogleCloudPlatform/khi/pkg/generated/khifile/v6"
)

func TestLogTypesRegistered(t *testing.T) {
	testCases := []struct {
		desc            string
		logType         *pb.LogType
		wantLabel       string
		wantDescription string
	}{
		// Cloud LB L7 access log type registers with the expected label and description.
		{
			desc:            "L7 access log type",
			logType:         LogTypeCloudLBL7Access,
			wantLabel:       "cloud lb l7",
			wantDescription: "Cloud Load Balancing L7 Access Logs",
		},
		// Cloud LB L4 log type registers with the expected label and description.
		{
			desc:            "L4 flow and proxy log type",
			logType:         LogTypeCloudLBL4Access,
			wantLabel:       "cloud lb l4",
			wantDescription: "Cloud Load Balancing L4 Flow and Proxy Logs",
		},
		// Cloud LB audit log type registers with the expected label and description.
		{
			desc:            "resource audit log type",
			logType:         LogTypeCloudLBAudit,
			wantLabel:       "cloud lb audit",
			wantDescription: "Cloud Load Balancing Resource Audit Logs",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			if tc.logType == nil {
				t.Fatalf("log type is nil")
			}
			if tc.logType.GetLabel() != tc.wantLabel {
				t.Errorf("GetLabel() = %q, want %q", tc.logType.GetLabel(), tc.wantLabel)
			}
			if tc.logType.GetDescription() != tc.wantDescription {
				t.Errorf("GetDescription() = %q, want %q", tc.logType.GetDescription(), tc.wantDescription)
			}
		})
	}
}
