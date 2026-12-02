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

package mdtemplate

import (
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"gopkg.in/yaml.v3"

	"github.com/GoogleCloudPlatform/khi/pkg/server/workbench"
)

// TestFormatAppliedFilter verifies markdown explanation and YAML literal block formatting for applied filters.
func TestFormatAppliedFilter(t *testing.T) {
	type parsedQueries struct {
		TimelineQuery          string `yaml:"timelineQuery"`
		TimelineExclusionQuery string `yaml:"timelineExclusionQuery"`
		LogQuery               string `yaml:"logQuery"`
	}

	testCases := []struct {
		name        string
		input       workbench.AppliedFilter
		want        string
		wantQueries parsedQueries
	}{
		// Formats all filter fields and UTC timestamps into a YAML block.
		{
			name: "full filter with timestamps",
			input: workbench.AppliedFilter{
				TimelineQuery:               `t.path.namespace == "kube-system"`,
				TimelineExclusionQuery:      `t.name.contains("pause")`,
				LogQuery:                    `severity >= WARNING`,
				StartTime:                   time.Date(2026, time.September, 24, 1, 0, 0, 0, time.UTC),
				EndTime:                     time.Date(2026, time.September, 24, 2, 0, 0, 0, time.UTC),
				ExcludeTimelinesWithoutLogs: true,
			},
			want: strings.Join([]string{
				"## Applied filter",
				"Enter these values in the KHI Web UI filter to see the same data.",
				"",
				"```yaml",
				"timelineQuery: |-",
				`  t.path.namespace == "kube-system"`,
				"timelineExclusionQuery: |-",
				`  t.name.contains("pause")`,
				"logQuery: |-",
				"  severity >= WARNING",
				"startTime: 2026-09-24T01:00:00Z",
				"endTime: 2026-09-24T02:00:00Z",
				"excludeTimelinesWithoutLogs: true",
				"```",
			}, "\n"),
			wantQueries: parsedQueries{
				TimelineQuery:          `t.path.namespace == "kube-system"`,
				TimelineExclusionQuery: `t.name.contains("pause")`,
				LogQuery:               `severity >= WARNING`,
			},
		},
		// Preserves YAML-significant characters and adds explicit indentation for leading spaces.
		{
			name: "queries that are not valid plain YAML scalars",
			input: workbench.AppliedFilter{
				TimelineQuery:          "!has(t.path.namespace)",
				TimelineExclusionQuery: "t.name == \"a\" ||\n" + `t.name.startsWith("b: c")`,
				LogQuery:               `  l.summary.contains("#")`,
			},
			want: strings.Join([]string{
				"## Applied filter",
				"Enter these values in the KHI Web UI filter to see the same data.",
				"",
				"```yaml",
				"timelineQuery: |-",
				"  !has(t.path.namespace)",
				"timelineExclusionQuery: |-",
				`  t.name == "a" ||`,
				`  t.name.startsWith("b: c")`,
				"logQuery: |2-",
				`    l.summary.contains("#")`,
				`startTime: ""`,
				`endTime: ""`,
				"excludeTimelinesWithoutLogs: false",
				"```",
			}, "\n"),
			wantQueries: parsedQueries{
				TimelineQuery:          "!has(t.path.namespace)",
				TimelineExclusionQuery: "t.name == \"a\" ||\n" + `t.name.startsWith("b: c")`,
				LogQuery:               `  l.summary.contains("#")`,
			},
		},
		// Adds explicit indentation indicator when the first non-empty line starts with spaces or tabs.
		{
			name: "queries led by tabs or blank lines",
			input: workbench.AppliedFilter{
				TimelineQuery:          "\t" + `t.name == "a"`,
				TimelineExclusionQuery: "\n" + "\t" + `t.name == "b"`,
				LogQuery:               "\n" + "  severity >= WARNING",
			},
			want: strings.Join([]string{
				"## Applied filter",
				"Enter these values in the KHI Web UI filter to see the same data.",
				"",
				"```yaml",
				"timelineQuery: |2-",
				"  \t" + `t.name == "a"`,
				"timelineExclusionQuery: |2-",
				"  ",
				"  \t" + `t.name == "b"`,
				"logQuery: |2-",
				"  ",
				"    severity >= WARNING",
				`startTime: ""`,
				`endTime: ""`,
				"excludeTimelinesWithoutLogs: false",
				"```",
			}, "\n"),
			wantQueries: parsedQueries{
				TimelineQuery:          "\t" + `t.name == "a"`,
				TimelineExclusionQuery: "\n" + "\t" + `t.name == "b"`,
				LogQuery:               "\n" + "  severity >= WARNING",
			},
		},
		// Normalizes CRLF and CR line endings in queries to LF in the formatted YAML block.
		{
			name: "queries with CRLF and CR line endings are normalized to LF",
			input: workbench.AppliedFilter{
				TimelineQuery:          "t.name == \"a\"\r\nt.name == \"b\"",
				TimelineExclusionQuery: "\r\n  t.name == \"c\"",
				LogQuery:               "severity >= WARNING\rl.summary.contains(\"err\")",
			},
			want: strings.Join([]string{
				"## Applied filter",
				"Enter these values in the KHI Web UI filter to see the same data.",
				"",
				"```yaml",
				"timelineQuery: |-",
				`  t.name == "a"`,
				`  t.name == "b"`,
				"timelineExclusionQuery: |2-",
				"  ",
				`    t.name == "c"`,
				"logQuery: |-",
				"  severity >= WARNING",
				`  l.summary.contains("err")`,
				`startTime: ""`,
				`endTime: ""`,
				"excludeTimelinesWithoutLogs: false",
				"```",
			}, "\n"),
			wantQueries: parsedQueries{
				TimelineQuery:          "t.name == \"a\"\n" + `t.name == "b"`,
				TimelineExclusionQuery: "\n" + "  " + `t.name == "c"`,
				LogQuery:               "severity >= WARNING\n" + `l.summary.contains("err")`,
			},
		},
		// Renders empty strings as quoted empty YAML values when all fields are zero.
		{
			name: "empty filter with zero timestamps",
			input: workbench.AppliedFilter{
				ExcludeTimelinesWithoutLogs: false,
			},
			want: strings.Join([]string{
				"## Applied filter",
				"Enter these values in the KHI Web UI filter to see the same data.",
				"",
				"```yaml",
				`timelineQuery: ""`,
				`timelineExclusionQuery: ""`,
				`logQuery: ""`,
				`startTime: ""`,
				`endTime: ""`,
				"excludeTimelinesWithoutLogs: false",
				"```",
			}, "\n"),
			wantQueries: parsedQueries{},
		},
		// Expands the outer markdown code fence when a query contains triple backticks.
		{
			name: "query containing triple backticks expands outer fence",
			input: workbench.AppliedFilter{
				TimelineQuery: `t.name == "` + "```" + `"`,
			},
			want: strings.Join([]string{
				"## Applied filter",
				"Enter these values in the KHI Web UI filter to see the same data.",
				"",
				"````yaml",
				"timelineQuery: |-",
				`  t.name == "` + "```" + `"`,
				`timelineExclusionQuery: ""`,
				`logQuery: ""`,
				`startTime: ""`,
				`endTime: ""`,
				"excludeTimelinesWithoutLogs: false",
				"````",
			}, "\n"),
			wantQueries: parsedQueries{
				TimelineQuery: `t.name == "` + "```" + `"`,
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := FormatAppliedFilter(tc.input)

			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("FormatAppliedFilter() mismatch (-want +got):\n%s", diff)
			}

			prefix, rest, found := strings.Cut(got, "yaml\n")
			if !found {
				t.Fatalf("FormatAppliedFilter() output has no yaml block: %q", got)
			}
			fence := prefix[strings.LastIndex(prefix, "\n")+1:]
			if len(fence) < 3 || strings.Trim(fence, "`") != "" {
				t.Fatalf("invalid opening yaml fence %q in %q", fence, got)
			}
			if !strings.HasSuffix(rest, "\n"+fence) {
				t.Fatalf("FormatAppliedFilter() output does not end with matching fence %q: %q", fence, got)
			}
			yamlBody := strings.TrimSuffix(rest, "\n"+fence)
			var gotQueries parsedQueries
			if err := yaml.Unmarshal([]byte(yamlBody), &gotQueries); err != nil {
				t.Fatalf("failed to parse the yaml block: %v", err)
			}
			if diff := cmp.Diff(tc.wantQueries, gotQueries); diff != "" {
				t.Errorf("parsed yaml queries mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
