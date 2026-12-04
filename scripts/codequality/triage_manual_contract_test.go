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
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/scripts/codequality/internal/advisorycheck"
	"github.com/GoogleCloudPlatform/khi/scripts/codequality/internal/astcheck"
	"github.com/GoogleCloudPlatform/khi/scripts/codequality/internal/decisioncheck"
	"github.com/GoogleCloudPlatform/khi/scripts/codequality/internal/gotestutil"
	"github.com/GoogleCloudPlatform/khi/scripts/codequality/internal/report"
	"github.com/GoogleCloudPlatform/khi/scripts/codequality/internal/rule"
)

// TestCodequalityTriageManualBijection verifies a 1-to-1 match between every registered codequality check ID and its remediation manual under .agents/skills/codequality_triage/references/.
func TestCodequalityTriageManualBijection(t *testing.T) {
	repoRoot, err := gotestutil.ResolveRepoRoot("")
	if err != nil {
		t.Fatalf("ResolveRepoRoot() error: %v", err)
	}

	wantIDs := collectExpectedTriageCheckIDs(t, repoRoot)
	gotIDs := collectExistingTriageManualIDs(t, repoRoot)

	if diff := cmp.Diff(wantIDs, gotIDs); diff != "" {
		t.Errorf("triage manual coverage mismatch (-registered +manuals):\n%s", diff)
	}
}

// TestCodequalityTriageSkillIndexAndManualSections verifies that SKILL.md indexes every manual and each manual includes all required sections.
func TestCodequalityTriageSkillIndexAndManualSections(t *testing.T) {
	repoRoot, err := gotestutil.ResolveRepoRoot("")
	if err != nil {
		t.Fatalf("ResolveRepoRoot() error: %v", err)
	}
	skillBytes, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(rule.TriageSkillPath)))
	if err != nil {
		t.Fatalf("ReadFile(%s) error: %v", rule.TriageSkillPath, err)
	}
	skillContent := string(skillBytes)
	expectedIDs := collectExpectedTriageCheckIDs(t, repoRoot)

	for _, id := range expectedIDs {
		relLink := "references/" + id + ".md"
		if !strings.Contains(skillContent, relLink) {
			t.Errorf("%s missing link to %q", rule.TriageSkillPath, relLink)
		}
		assertManualRequiredSections(t, repoRoot, id)
	}
}

// TestGitHubReportsOmitAgentManualPaths verifies that GitHub PR comments and annotations stay strictly human-focused while local QA text and JSON include exact remediation manual paths.
func TestGitHubReportsOmitAgentManualPaths(t *testing.T) {
	rep := buildSampleContractReport()
	qaRep := report.ConvertReportsToQAReport("origin/main", rule.SpeedAll, rule.FilterAll, []*rule.Report{rep})

	prBody := report.FormatPRCommentBody("origin/main", []*rule.Report{rep}, report.PRCommentMeta{
		CommitSHA: "abcdef1234567890",
	})
	var summaryBuf, annotBuf, qaGHBuf, qaTextBuf, qaJSONBuf bytes.Buffer
	report.RenderGitHubSummary(&summaryBuf, rep)
	report.RenderGitHubAnnotations(&annotBuf, rep, 50)
	report.RenderQAGitHub(&qaGHBuf, qaRep)
	report.RenderQAText(&qaTextBuf, qaRep, gotestutil.TermStyle{})
	if err := report.RenderQAJSON(&qaJSONBuf, qaRep); err != nil {
		t.Fatalf("RenderQAJSON() error: %v", err)
	}

	assertNoAgentPathTokens(t, "FormatPRCommentBody", prBody)
	assertNoAgentPathTokens(t, "RenderGitHubSummary", summaryBuf.String())
	assertNoAgentPathTokens(t, "RenderGitHubAnnotations", annotBuf.String())
	assertNoAgentPathTokens(t, "RenderQAGitHub", qaGHBuf.String())

	wantManual := ".agents/skills/codequality_triage/references/func_cognitive.md"
	if !strings.Contains(qaTextBuf.String(), "Manual: "+wantManual) {
		t.Errorf("RenderQAText() missing %q in:\n%s", "Manual: "+wantManual, qaTextBuf.String())
	}
	if !strings.Contains(qaJSONBuf.String(), `"`+wantManual+`"`) {
		t.Errorf("RenderQAJSON() missing %q in:\n%s", wantManual, qaJSONBuf.String())
	}
}

func collectExpectedTriageCheckIDs(t *testing.T, repoRoot string) []string {
	t.Helper()
	ids := []string{"directive", "function_similarity"}
	for _, spec := range rule.AllRuleSpecs() {
		ids = append(ids, string(spec.ID))
	}
	ids = append(ids, astcheck.AllConventionRules()...)
	ids = append(ids, astcheck.AllUnusedExportRules()...)
	ids = append(ids, advisorycheck.AllCheckNames()...)

	decRules, err := decisioncheck.LoadRulesDir(filepath.Join(repoRoot, "scripts", "codequality", "rules"))
	if err != nil {
		t.Fatalf("LoadRulesDir() error: %v", err)
	}
	for _, decRule := range decRules {
		for _, q := range decRule.Questions {
			ids = append(ids, decRule.ID+"/"+q.ID)
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids)
}

func collectExistingTriageManualIDs(t *testing.T, repoRoot string) []string {
	t.Helper()
	manualRoot := filepath.Join(repoRoot, filepath.FromSlash(rule.TriageManualDir))
	var ids []string
	err := filepath.WalkDir(manualRoot, func(fullPath string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".md") {
			return nil
		}
		rel, relErr := filepath.Rel(manualRoot, fullPath)
		if relErr != nil {
			return relErr
		}
		ids = append(ids, strings.TrimSuffix(filepath.ToSlash(rel), ".md"))
		return nil
	})
	if err != nil {
		t.Fatalf("WalkDir(%s) error: %v", manualRoot, err)
	}
	slices.Sort(ids)
	return ids
}

func assertManualRequiredSections(t *testing.T, repoRoot string, id string) {
	t.Helper()
	relPath := rule.TriageManualPath(id)
	raw, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(relPath)))
	if err != nil {
		t.Fatalf("ReadFile(%s) error: %v", relPath, err)
	}
	body := string(raw)
	required := []string{
		"# `" + id + "`",
		"## Why This Rule Exists",
		"## Common Causes and How to Respond",
		"## Verification",
	}
	for _, heading := range required {
		if !strings.Contains(body, heading) {
			t.Errorf("%s missing required heading %q", relPath, heading)
		}
	}
	causeGroups := 0
	for line := range strings.SplitSeq(body, "\n") {
		if strings.HasPrefix(line, "### ") {
			causeGroups++
		}
	}
	if causeGroups < 2 {
		t.Errorf("%s has %d root-cause subsections (###), want at least 2", relPath, causeGroups)
	}
}

func buildSampleContractReport() *rule.Report {
	return &rule.Report{
		Language:         "Go",
		BaseLabel:        "origin/main",
		ProdFilesChanged: 1,
		FuncsEvaluated:   1,
		Findings: []rule.Finding{
			{
				Rule:    rule.RuleFuncCognitive,
				Kind:    rule.ViolationHardLimit,
				File:    "pkg/sample/sample.go",
				Line:    12,
				Subject: "Evaluate",
				After:   18,
				Limit:   15,
				Detail:  "cognitive complexity 18 exceeds limit 15",
			},
		},
	}
}

func assertNoAgentPathTokens(t *testing.T, label string, output string) {
	t.Helper()
	for _, token := range []string{".agents/", "SKILL.md", "Manual:"} {
		if strings.Contains(output, token) {
			t.Errorf("%s unexpectedly leaked agent token %q:\n%s", label, token, output)
		}
	}
}
