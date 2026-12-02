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

package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/GoogleCloudPlatform/khi/scripts/codequality/internal/gotestutil"
	"github.com/GoogleCloudPlatform/khi/scripts/codequality/internal/rule"
)

// TestShouldRunTSFastStyle verifies language, speed, filter, and diff gating for fast TypeScript spec style checks.
func TestShouldRunTSFastStyle(t *testing.T) {
	specDiff := gotestutil.DiffResult{
		TSChangedTestLines: map[string]map[int]struct{}{"web/src/app/demo.spec.ts": {2: {}}},
	}
	testCases := []struct {
		name    string
		flags   cliFlags
		speed   rule.Speed
		filter  rule.Filter
		diffRes gotestutil.DiffResult
		want    bool
	}{
		// Runs for lang=all in fast must mode when a TS spec changed.
		{name: "lang all fast must with changed spec", flags: cliFlags{lang: "all"}, speed: rule.SpeedFast, filter: rule.FilterMust, diffRes: specDiff, want: true},
		// Runs for lang=ts in all/all mode when a TS spec changed.
		{name: "lang ts all all with changed spec", flags: cliFlags{lang: "ts"}, speed: rule.SpeedAll, filter: rule.FilterAll, diffRes: specDiff, want: true},
		// Skips when lang=go.
		{name: "lang go skips TS fast style", flags: cliFlags{lang: "go"}, speed: rule.SpeedFast, filter: rule.FilterMust, diffRes: specDiff, want: false},
		// Skips when speed=slow.
		{name: "slow speed skips TS fast style", flags: cliFlags{lang: "ts"}, speed: rule.SpeedSlow, filter: rule.FilterMust, diffRes: specDiff, want: false},
		// Skips when filter=advisory.
		{name: "advisory filter skips TS fast style", flags: cliFlags{lang: "ts"}, speed: rule.SpeedFast, filter: rule.FilterAdvisory, diffRes: specDiff, want: false},
		// Skips when no TS spec files changed.
		{name: "empty spec diff skips TS fast style", flags: cliFlags{lang: "ts"}, speed: rule.SpeedFast, filter: rule.FilterMust, diffRes: gotestutil.DiffResult{}, want: false},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := shouldRunTSFastStyle(tc.flags, tc.speed, tc.filter, tc.diffRes)

			if got != tc.want {
				t.Errorf("shouldRunTSFastStyle() = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestRunCLITSSpecAAAPhaseComment verifies end-to-end fast MUSTFIX enforcement on changed TypeScript spec files.
func TestRunCLITSSpecAAAPhaseComment(t *testing.T) {
	testCases := []struct {
		name       string
		specSrc    string
		wantCode   int
		wantStdout string
	}{
		// Fails fast must check with exit code 1 and aaa_phase_comment when a spec adds a standalone Arrange label.
		{
			name: "standalone Arrange comment fails fast must",
			specSrc: `describe('Demo', () => {
  it('adds numbers', () => {
    // Arrange.
    const x = 1;

    expect(x).toBe(1);
  });
});
`,
			wantCode:   1,
			wantStdout: `"aaa_phase_comment"`,
		},
		// Passes fast must check with exit code 0 when phases are separated by blank lines only.
		{
			name: "blank line separation passes fast must",
			specSrc: `describe('Demo', () => {
  it('adds numbers', () => {
    const x = 1;

    expect(x).toBe(1);
  });
});
`,
			wantCode:   0,
			wantStdout: `"mustfix": []`,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			repoDir := t.TempDir()
			runGitCmd(t, repoDir, "init", "-b", "main")
			writeFiles(t, repoDir, map[string]string{
				"go.mod": `module example.com/tsstylemod

go 1.24
`,
			})
			runGitCmd(t, repoDir, "add", ".")
			runGitCmd(t, repoDir, "commit", "-m", "base")
			writeFiles(t, repoDir, map[string]string{
				"web/src/app/demo.spec.ts": tc.specSrc,
			})
			runGitCmd(t, repoDir, "add", ".")
			runGitCmd(t, repoDir, "commit", "-m", "add spec")
			var stdout, stderr bytes.Buffer

			code, err := runCLI(context.Background(), cliEnv{
				args:   []string{"check", "--repo-root=" + repoDir, "--vcs=git", "--base=HEAD~1", "--speed=fast", "--filter=must", "--format=json"},
				stdout: &stdout,
				stderr: &stderr,
				getenv: func(string) string { return "" },
			})

			if err != nil {
				t.Fatalf("runCLI() unexpected error: %v (stderr=%s)", err, stderr.String())
			}
			if code != tc.wantCode {
				t.Errorf("runCLI() code = %d, want %d\nstdout:\n%s", code, tc.wantCode, stdout.String())
			}
			if !strings.Contains(stdout.String(), tc.wantStdout) {
				t.Errorf("stdout missing %q:\n%s", tc.wantStdout, stdout.String())
			}
		})
	}
}
