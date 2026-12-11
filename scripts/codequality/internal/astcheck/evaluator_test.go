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

package astcheck

import (
	"maps"
	"os"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/scripts/codequality/internal/rule"
)

func TestEvaluateRulesRatchetAndSuppression(t *testing.T) {
	th := rule.DefaultThresholds()
	th.Limits[rule.RuleFuncCognitive] = 2
	th.Limits[rule.RuleTRunCognitive] = 1
	th.Limits[rule.RuleTestHelperCognitive] = 1
	th.Limits[rule.RuleCodeClone] = 4

	targetFiles := map[string]string{
		"pkg/peer/peer.go": `package peer

func PeerClone(xs []int) int {
	n := 0
	k := 1
	for _, x := range xs {
		n += x * k
	}
	return n
}
`,
		"pkg/svc/empty_diff.go": "package svc\n",
		"pkg/svc/util.go": `package svc

func Untouched() {}

func ExistingHelper(x int) int {
	if x > 0 {
		if x > 1 {
			return x
		}
	}
	return 0
}
`,
		"pkg/svc/new_util.go": `package svc

// CODEQUALITY_ALLOW(broken_directive)

// CODEQUALITY_ALLOW(func_cognitive, dispatch): intentional opcode dispatch
func AllowedDispatch(x int) int {
	if x > 0 {
		if x > 1 {
			return x
		}
	}
	return 0
}

func RegressedLegacy(x int, a int, flag bool) int {
	if flag {
		return a
	}
	if x > 0 {
		if x > 1 {
			if x > 2 {
				return x
			}
		}
	}
	return 0
}

func ClonedInNew(ys []int) int {
	m := 0
	j := 1
	for _, y := range ys {
		m += y * j
	}
	return m
}

func EmptyBody() {
}
`,
		"pkg/svc/gen_test.go": "// Code generated. DO NOT EDIT.\npackage svc\n",
		"pkg/svc/svc_test.go": `package svc

import "testing"

// TestSvc verifies nested subtest behavior.
func TestSvc(t *testing.T) {
	t.Run("untouched_sub", func(t *testing.T) {})
	t.Run("branchy", func(t *testing.T) {
		if true {
			if true {
			}
		}
	})
}

func complexHelper(a, b bool) int {
	if a {
		if b {
			return 1
		}
	}
	return 0
}
`,
	}

	baseFiles := map[string]string{
		"pkg/svc/util.go": targetFiles["pkg/svc/util.go"],
		"pkg/svc/legacy.go": `package svc

func RegressedLegacy(x int) int {
	if x > 0 {
		if x > 1 {
			return x
		}
	}
	return 0
}
`,
	}

	peerReads := 0
	res, err := Evaluate(Options{
		Thresholds: th,
		ChangedProdLinesByFile: map[string]map[int]struct{}{
			"pkg/svc/empty_diff.go": {},
			"pkg/svc/util.go":       {7: {}},
			"pkg/svc/new_util.go":   {7: {}, 16: {}, 30: {}, 39: {}},
			"pkg/svc/missing.go":    {1: {}},
		},
		ChangedTestLinesByFile: map[string]map[int]struct{}{
			"pkg/svc/gen_test.go": {1: {}},
			"pkg/svc/svc_test.go": {9: {}, 17: {}},
		},
		DeletedGoFiles:   []string{"pkg/svc/legacy.go"},
		CloneCorpusFiles: []string{"pkg/peer/peer.go", "pkg/peer/peer.go", "pkg/svc/new_util.go", "pkg/peer/missing_corpus.go"},
		ReadTargetFile: func(relPath string) ([]byte, error) {
			if relPath == "pkg/peer/peer.go" {
				peerReads++
			}
			s, ok := targetFiles[relPath]
			if !ok {
				return nil, os.ErrNotExist
			}
			return []byte(s), nil
		},
		ReadBaseFile: func(relPath string) ([]byte, bool, error) {
			s, ok := baseFiles[relPath]
			return []byte(s), ok, nil
		},
	})
	if err != nil {
		t.Fatalf("Evaluate() unexpected error: %v", err)
	}
	if peerReads != 1 {
		t.Errorf("peerReads = %d, want 1", peerReads)
	}
	if res.FuncsEvaluated != 8 {
		t.Errorf("FuncsEvaluated = %d, want 8", res.FuncsEvaluated)
	}
	if len(res.DirectiveErrors) != 1 {
		t.Errorf("len(DirectiveErrors) = %d, want 1", len(res.DirectiveErrors))
	}

	gotFileKeys := slices.Sorted(maps.Keys(res.Files))
	wantFileKeys := []string{"pkg/svc/new_util.go", "pkg/svc/svc_test.go", "pkg/svc/util.go"}
	if diff := cmp.Diff(wantFileKeys, gotFileKeys); diff != "" {
		t.Errorf("Files keys mismatch (-want +got):\n%s", diff)
	}

	var gotTouchedNames []string
	for _, fn := range res.TouchedFuncs["pkg/svc/new_util.go"] {
		gotTouchedNames = append(gotTouchedNames, fn.DisplayName)
	}
	wantTouchedNames := []string{"AllowedDispatch", "RegressedLegacy", "ClonedInNew", "EmptyBody"}
	if diff := cmp.Diff(wantTouchedNames, gotTouchedNames); diff != "" {
		t.Errorf("TouchedFuncs mismatch (-want +got):\n%s", diff)
	}

	wantEvaluatedLines := map[string]map[int]struct{}{
		"pkg/svc/util.go":     {1: {}, 5: {}, 7: {}},
		"pkg/svc/new_util.go": {1: {}, 6: {}, 7: {}, 15: {}, 16: {}, 29: {}, 30: {}, 38: {}, 39: {}},
		"pkg/svc/svc_test.go": {1: {}, 6: {}, 8: {}, 9: {}, 16: {}, 17: {}},
	}
	if diff := cmp.Diff(wantEvaluatedLines, res.EvaluatedLines); diff != "" {
		t.Errorf("EvaluatedLines mismatch (-want +got):\n%s", diff)
	}

	wantSuppressed := []rule.SuppressedItem{
		{
			Rule:     rule.RuleFuncCognitive,
			File:     "pkg/svc/new_util.go",
			Line:     6,
			Subject:  "AllowedDispatch",
			Category: "dispatch",
			Reason:   "intentional opcode dispatch",
			After:    3,
			Limit:    2,
		},
	}
	if diff := cmp.Diff(wantSuppressed, res.Suppressed); diff != "" {
		t.Errorf("Suppressed mismatch (-want +got):\n%s", diff)
	}

	wantFindings := []rule.Finding{
		{
			Rule:    rule.RuleCatchAllFilename,
			Kind:    rule.ViolationHardLimit,
			File:    "pkg/svc/new_util.go",
			Line:    1,
			EndLine: 1,
			Subject: "<filename>",
			After:   1,
			Limit:   0,
			Detail:  `file "new_util.go" uses catch-all suffix "_util.go"; group code into domain-named files`,
		},
		{
			Rule:      rule.RuleFuncCognitive,
			Kind:      rule.ViolationRatchetRegression,
			File:      "pkg/svc/new_util.go",
			Line:      15,
			EndLine:   27,
			Subject:   "RegressedLegacy",
			Before:    3,
			HasBefore: true,
			After:     7,
			Limit:     2,
			Hotspots: []rule.Hotspot{
				{Line: 16, Delta: 1, Summary: "+1 (if)"},
				{Line: 19, Delta: 1, Summary: "+1 (if)"},
				{Line: 20, Delta: 2, Summary: "+2 (nested if, depth=1)"},
				{Line: 21, Delta: 3, Summary: "+3 (nested if, depth=2)"},
			},
		},
		{
			Rule:    rule.RuleCodeClone,
			Kind:    rule.ViolationHardLimit,
			File:    "pkg/svc/new_util.go",
			Line:    30,
			EndLine: 35,
			Subject: "ClonedInNew",
			After:   5,
			Limit:   4,
			Detail:  "lines 30-35 duplicate 5 normalized statements from pkg/peer/peer.go:4-9 (PeerClone)",
		},
		{
			Rule:    rule.RuleTRunCognitive,
			Kind:    rule.ViolationHardLimit,
			File:    "pkg/svc/svc_test.go",
			Line:    8,
			EndLine: 13,
			Subject: "TestSvc [t.Run(branchy)]",
			After:   3,
			Limit:   1,
			Hotspots: []rule.Hotspot{
				{Line: 9, Delta: 1, Summary: "+1 (if)"},
				{Line: 10, Delta: 2, Summary: "+2 (nested if, depth=1)"},
			},
		},
		{
			Rule:    rule.RuleTestHelperCognitive,
			Kind:    rule.ViolationHardLimit,
			File:    "pkg/svc/svc_test.go",
			Line:    16,
			EndLine: 23,
			Subject: "complexHelper",
			After:   3,
			Limit:   1,
			Hotspots: []rule.Hotspot{
				{Line: 17, Delta: 1, Summary: "+1 (if)"},
				{Line: 18, Delta: 2, Summary: "+2 (nested if, depth=1)"},
			},
		},
	}
	if diff := cmp.Diff(wantFindings, res.Findings); diff != "" {
		t.Errorf("Findings mismatch (-want +got):\n%s", diff)
	}
}

func TestEvaluateZeroCloneThreshold(t *testing.T) {
	th := rule.DefaultThresholds()
	th.Limits[rule.RuleCodeClone] = 0

	files := map[string]string{
		"pkg/a/a.go": "package a\nfunc One() int { return 1 }\n",
		"pkg/b/b.go": "package b\nfunc Two() int { return 2 }\n",
	}

	res, err := Evaluate(Options{
		Thresholds:             th,
		ChangedProdLinesByFile: map[string]map[int]struct{}{"pkg/a/a.go": {2: {}}},
		CloneCorpusFiles:       []string{"pkg/b/b.go"},
		ReadTargetFile: func(relPath string) ([]byte, error) {
			return []byte(files[relPath]), nil
		},
	})
	if err != nil {
		t.Fatalf("Evaluate() unexpected error: %v", err)
	}
	if len(res.Findings) != 1 || res.Findings[0].Rule != rule.RuleCodeClone {
		t.Fatalf("Findings = %+v, want single RuleCodeClone finding", res.Findings)
	}
}

func TestEvaluateDynamicScopeExcludesReorderedAndCommentOnlyFunctions(t *testing.T) {
	baseSrc := `package svc

type item int

func Extern()

func WithDirective(v int) int { return v }

func Helper(x int) int {
	return x + 1
}

func Moved(a int) int {
	return a * 2
}
`
	targetSrc := `package svc

type item int

func Extern()

// Moved doubles a after being moved above Helper with a new GoDoc comment.
func Moved(a int) int {
	// inline comment added
	return a * 2
}

// CODEQUALITY_ALLOW(func_uncovered_lines, external): external OS boundary
func WithDirective(v int) int { return v }

// Helper increments x by 2 instead of 1.
func Helper(x int) int {
	return x + 2
}
`
	res, err := Evaluate(Options{
		Thresholds: rule.DefaultThresholds(),
		ChangedProdLinesByFile: map[string]map[int]struct{}{
			"pkg/svc/svc.go": {8: {}, 9: {}, 10: {}, 11: {}, 14: {}, 18: {}},
		},
		ReadTargetFile: func(string) ([]byte, error) {
			return []byte(targetSrc), nil
		},
		ReadBaseFile: func(string) ([]byte, bool, error) {
			return []byte(baseSrc), true, nil
		},
	})
	if err != nil {
		t.Fatalf("Evaluate() error: %v", err)
	}

	wantDynLines := map[string]map[int]struct{}{
		"pkg/svc/svc.go": {14: {}, 18: {}},
	}
	if diff := cmp.Diff(wantDynLines, res.DynamicChangedLines); diff != "" {
		t.Errorf("DynamicChangedLines mismatch (-want +got):\n%s", diff)
	}
}

// TestEvaluateTestEntryCognitive verifies test_entry_cognitive hard limits, t.Run exclusion, legacy ratcheting, and protocol suppression.
func TestEvaluateTestEntryCognitive(t *testing.T) {
	th := rule.DefaultThresholds()
	th.Limits[rule.RuleTestEntryCognitive] = 2
	th.Limits[rule.RuleTRunCognitive] = 10

	testCases := []struct {
		name           string
		baseSrc        string
		targetSrc      string
		changedLines   map[int]struct{}
		wantFindings   []rule.Finding
		wantSuppressed int
	}{
		// New Test* function with top-level branching exceeding limit triggers HARD_LIMIT while nested t.Run branching is excluded from test_entry_cognitive.
		{
			name: "new unwrapped Test body exceeds limit while t.Run complexity is excluded",
			targetSrc: `package svc

import "testing"

func TestUnwrapped(t *testing.T) {
	if true {
		if true {
			t.Log("nested")
		}
	}
	t.Run("sub", func(t *testing.T) {
		if true {
			if true {
				t.Log("inside subtest")
			}
		}
	})
}
`,
			changedLines: map[int]struct{}{6: {}},
			wantFindings: []rule.Finding{
				{
					Rule:    rule.RuleTestEntryCognitive,
					Kind:    rule.ViolationHardLimit,
					File:    "pkg/svc/svc_test.go",
					Line:    5,
					EndLine: 18,
					Subject: "TestUnwrapped",
					After:   3,
					Limit:   2,
					Hotspots: []rule.Hotspot{
						{Line: 6, Delta: 1, Summary: "+1 (if)"},
						{Line: 7, Delta: 2, Summary: "+2 (nested if, depth=1)"},
					},
				},
			},
		},
		// Legacy Test* over the limit passes when unchanged and does not worsen.
		{
			name: "legacy Test over limit passes ratchet when not worsened",
			baseSrc: `package svc

import "testing"

func TestLegacy(t *testing.T) {
	if true {
		if true {
			t.Log("old")
		}
	}
}
`,
			targetSrc: `package svc

import "testing"

func TestLegacy(t *testing.T) {
	if true {
		if true {
			t.Log("updated")
		}
	}
}
`,
			changedLines: map[int]struct{}{8: {}},
			wantFindings: nil,
		},
		// Legacy Test* over the limit triggers RATCHET_REGRESSION when entry cognitive complexity increases.
		{
			name: "legacy Test over limit triggers ratchet regression when worsened",
			baseSrc: `package svc

import "testing"

func TestLegacy(t *testing.T) {
	if true {
		if true {
			t.Log("old")
		}
	}
}
`,
			targetSrc: `package svc

import "testing"

func TestLegacy(t *testing.T) {
	if true {
		if true {
			if true {
				t.Log("deeper")
			}
		}
	}
}
`,
			changedLines: map[int]struct{}{8: {}},
			wantFindings: []rule.Finding{
				{
					Rule:      rule.RuleTestEntryCognitive,
					Kind:      rule.ViolationRatchetRegression,
					File:      "pkg/svc/svc_test.go",
					Line:      5,
					EndLine:   13,
					Subject:   "TestLegacy",
					Before:    3,
					HasBefore: true,
					After:     6,
					Limit:     2,
					Hotspots: []rule.Hotspot{
						{Line: 6, Delta: 1, Summary: "+1 (if)"},
						{Line: 7, Delta: 2, Summary: "+2 (nested if, depth=1)"},
						{Line: 8, Delta: 3, Summary: "+3 (nested if, depth=2)"},
					},
				},
			},
		},
		// Protocol allow directive for test_entry_cognitive suppresses a HARD_LIMIT violation cleanly.
		{
			name: "protocol directive suppresses hard limit",
			targetSrc: `package svc

import "testing"

// CODEQUALITY_ALLOW(test_entry_cognitive, protocol): external harness lifecycle
func TestAllowed(t *testing.T) {
	if true {
		if true {
			t.Log("nested")
		}
	}
}
`,
			changedLines:   map[int]struct{}{7: {}},
			wantFindings:   nil,
			wantSuppressed: 1,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := Evaluate(Options{
				Thresholds:             th,
				SkipCloneScan:          true,
				ChangedTestLinesByFile: map[string]map[int]struct{}{"pkg/svc/svc_test.go": tc.changedLines},
				ReadTargetFile: func(string) ([]byte, error) {
					return []byte(tc.targetSrc), nil
				},
				ReadBaseFile: func(string) ([]byte, bool, error) {
					if tc.baseSrc == "" {
						return nil, false, nil
					}
					return []byte(tc.baseSrc), true, nil
				},
			})
			if err != nil {
				t.Fatalf("Evaluate() unexpected error: %v", err)
			}
			if diff := cmp.Diff(tc.wantFindings, res.Findings); diff != "" {
				t.Errorf("Findings mismatch (-want +got):\n%s", diff)
			}
			if len(res.Suppressed) != tc.wantSuppressed {
				t.Errorf("len(Suppressed) = %d, want %d", len(res.Suppressed), tc.wantSuppressed)
			}
		})
	}
}

// TestEvaluateTestAssertionGuardExemption verifies simple assertion guards incur zero cognitive cost in *_test.go across test entries, t.Run subtests, and test helpers, while production files still score them normally.
func TestEvaluateTestAssertionGuardExemption(t *testing.T) {
	th := rule.DefaultThresholds()
	th.Limits[rule.RuleFuncCognitive] = 1
	th.Limits[rule.RuleTRunCognitive] = 1
	th.Limits[rule.RuleTestHelperCognitive] = 1
	th.Limits[rule.RuleTestEntryCognitive] = 1

	prodSrc := `package svc

import "testing"

func ProdWithTestingGuards(t *testing.T, err error, got, want int) {
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != want {
		t.Errorf("got %d, want %d", got, want)
	}
}
`
	testSrc := `package svc

import "testing"

func TestLinearAssertions(t *testing.T) {
	var err error
	if err != nil {
		t.Fatalf("setup error: %v", err)
	}
	if 1 != 1 {
		t.Errorf("top-level mismatch")
	}
	t.Run("linear", func(t *testing.T) {
		if err != nil {
			t.Fatalf("act error: %v", err)
		}
		if 1 != 1 {
			t.Errorf("first mismatch")
		}
		run := func() {
			if err != nil {
				t.Fatalf("closure error: %v", err)
			}
		}
		run()
	})
}

func assertLinearHelper(t *testing.T, err error, got, want int) {
	t.Helper()
	if err != nil {
		t.Fatalf("helper error: %v", err)
	}
	if got != want {
		t.Errorf("got %d, want %d", got, want)
	}
}
`
	files := map[string]string{
		"pkg/svc/prod.go":     prodSrc,
		"pkg/svc/svc_test.go": testSrc,
	}

	res, err := Evaluate(Options{
		Thresholds:    th,
		SkipCloneScan: true,
		ChangedProdLinesByFile: map[string]map[int]struct{}{
			"pkg/svc/prod.go": {6: {}},
		},
		ChangedTestLinesByFile: map[string]map[int]struct{}{
			"pkg/svc/svc_test.go": {7: {}, 14: {}, 31: {}},
		},
		ReadTargetFile: func(relPath string) ([]byte, error) {
			return []byte(files[relPath]), nil
		},
	})
	if err != nil {
		t.Fatalf("Evaluate() unexpected error: %v", err)
	}

	wantFindings := []rule.Finding{
		{
			Rule:    rule.RuleFuncCognitive,
			Kind:    rule.ViolationHardLimit,
			File:    "pkg/svc/prod.go",
			Line:    5,
			EndLine: 12,
			Subject: "ProdWithTestingGuards",
			After:   2,
			Limit:   1,
			Hotspots: []rule.Hotspot{
				{Line: 6, Delta: 1, Summary: "+1 (if)"},
				{Line: 9, Delta: 1, Summary: "+1 (if)"},
			},
		},
	}
	if diff := cmp.Diff(wantFindings, res.Findings); diff != "" {
		t.Errorf("Findings mismatch (-want +got):\n%s", diff)
	}
}
