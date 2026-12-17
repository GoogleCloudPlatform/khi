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

package advisorycheck

import (
	"context"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/scripts/codequality/internal/rule"
)

// TestAnalyzeGoParamNilCheckAdded verifies param_nil_check_added detection for receiver, parameter, alias, switch, error-param, panic-guard, and test-file boundaries.
func TestAnalyzeGoParamNilCheckAdded(t *testing.T) {
	testCases := []struct {
		name             string
		targetFiles      map[string]string
		baseFiles        map[string]string
		changedFiles     []string
		changedLines     map[string]map[int]struct{}
		want             []advisoryCheckSnapshot
		wantFirstEvid    map[string]any
		wantReviewPrompt bool
	}{
		// Newly added receiver nil check triggers param_nil_check_added with receiver evidence and review prompt.
		{
			name: "receiver nil check triggers with evidence",
			targetFiles: map[string]string{
				"pkg/svc/runner.go": `package svc

type Runner struct{}

func (r *Runner) Run() {
	if r == nil {
		return
	}
}
`,
			},
			baseFiles:        map[string]string{"pkg/svc/runner.go": "package svc\n"},
			changedFiles:     []string{"pkg/svc/runner.go"},
			changedLines:     map[string]map[int]struct{}{"pkg/svc/runner.go": {6: {}}},
			want:             []advisoryCheckSnapshot{{Check: checkParamNilCheckAdded, File: "pkg/svc/runner.go", Symbol: "Run"}},
			wantFirstEvid:    map[string]any{"kind": "receiver", "identifier": "r", "before_count": 0, "after_count": 1},
			wantReviewPrompt: true,
		},
		// Newly added parameter nil checks with fallback injection or non-nil guard trigger with parameter identifiers.
		{
			name: "parameter fallback and non-nil checks trigger",
			targetFiles: map[string]string{
				"pkg/svc/cfg.go": `package svc

type Config struct{}

func Apply(cfg *Config, node *Config) {
	if cfg == nil {
		cfg = &Config{}
	}
	if node != nil {
		_ = node
	}
}
`,
			},
			baseFiles:    map[string]string{"pkg/svc/cfg.go": "package svc\n"},
			changedFiles: []string{"pkg/svc/cfg.go"},
			changedLines: map[string]map[int]struct{}{"pkg/svc/cfg.go": {6: {}, 9: {}}},
			want: []advisoryCheckSnapshot{
				{Check: checkParamNilCheckAdded, File: "pkg/svc/cfg.go", Symbol: "Apply"},
				{Check: checkParamNilCheckAdded, File: "pkg/svc/cfg.go", Symbol: "Apply"},
			},
		},
		// One-hop aliases (:= and var =), tagged switch case nil, and tagless switch case param == nil trigger param_nil_check_added.
		{
			name: "aliases and tagged or tagless switches trigger",
			targetFiles: map[string]string{
				"pkg/svc/alias.go": `package svc

type Config struct{}

func Handle(cfg *Config, opt *Config) {
	p := cfg
	if p == nil {
		return
	}
	var q = opt
	if q == nil {
		return
	}
	switch cfg {
	case nil:
		return
	}
	switch {
	case opt == nil:
		return
	}
}
`,
			},
			baseFiles:    map[string]string{"pkg/svc/alias.go": "package svc\n"},
			changedFiles: []string{"pkg/svc/alias.go"},
			changedLines: map[string]map[int]struct{}{"pkg/svc/alias.go": {7: {}, 11: {}, 15: {}, 19: {}}},
			want: []advisoryCheckSnapshot{
				{Check: checkParamNilCheckAdded, File: "pkg/svc/alias.go", Symbol: "Handle"},
				{Check: checkParamNilCheckAdded, File: "pkg/svc/alias.go", Symbol: "Handle"},
				{Check: checkParamNilCheckAdded, File: "pkg/svc/alias.go", Symbol: "Handle"},
				{Check: checkParamNilCheckAdded, File: "pkg/svc/alias.go", Symbol: "Handle"},
			},
		},
		// Error parameters, struct field checks, and local lookup results emit zero findings.
		{
			name: "error params struct fields and local lookups do not trigger",
			targetFiles: map[string]string{
				"pkg/svc/clean.go": `package svc

type Config struct {
	Name *string
}

func lookup() *Config { return nil }

func Process(cfg *Config, err error) error {
	if err != nil {
		return err
	}
	if cfg.Name == nil {
		return nil
	}
	res := lookup()
	if res == nil {
		return nil
	}
	return nil
}
`,
			},
			baseFiles:    map[string]string{"pkg/svc/clean.go": "package svc\n"},
			changedFiles: []string{"pkg/svc/clean.go"},
			changedLines: map[string]map[int]struct{}{"pkg/svc/clean.go": {10: {}, 13: {}, 17: {}}},
			want:         nil,
		},
		// Panic guards are exempt only at the top level of exported New* constructors (including after a closure); non-constructors, methods, unexported new*, void New*, non-camel Newly*, closures, and error-return guards trigger.
		{
			name: "panic guards exempt only in exported New constructors",
			targetFiles: map[string]string{
				"pkg/svc/guard.go": `package svc

import "errors"

type Config struct {
	ID string
	Fn func()
}

func New(cfg *Config) *Config {
	if cfg == nil {
		panic("nil cfg")
	}
	return cfg
}

func NewConfig(cfg *Config, dep *Config) *Config {
	if cfg == nil || cfg.ID == "" {
		panic("bad cfg")
	}
	onRun := func() {
		if cfg == nil {
			panic("deferred nil cfg")
		}
	}
	if dep == nil {
		panic("nil dep")
	}
	return &Config{
		ID: cfg.ID,
		Fn: onRun,
	}
}

func newConfig(cfg *Config) *Config {
	if cfg == nil {
		panic("nil cfg")
	}
	return cfg
}

func NewlyAdded(cfg *Config) *Config {
	if cfg == nil {
		panic("nil cfg")
	}
	return cfg
}

func NewVoid(cfg *Config) {
	if cfg == nil {
		panic("nil cfg")
	}
}

func (c *Config) NewChild(cfg *Config) *Config {
	if cfg == nil {
		panic("nil cfg")
	}
	return cfg
}

func Init(cfg *Config, other *Config) error {
	if cfg == nil {
		panic("nil cfg")
	}
	if cfg == nil || cfg.ID == "" {
		panic("bad cfg")
	}
	if other == nil {
		return errors.New("nil other")
	}
	return nil
}
`,
			},
			baseFiles:    map[string]string{"pkg/svc/guard.go": "package svc\n"},
			changedFiles: []string{"pkg/svc/guard.go"},
			changedLines: map[string]map[int]struct{}{
				"pkg/svc/guard.go": {11: {}, 18: {}, 22: {}, 26: {}, 36: {}, 43: {}, 50: {}, 56: {}, 63: {}, 66: {}, 69: {}},
			},
			want: []advisoryCheckSnapshot{
				{Check: checkParamNilCheckAdded, File: "pkg/svc/guard.go", Symbol: "NewConfig"},
				{Check: checkParamNilCheckAdded, File: "pkg/svc/guard.go", Symbol: "newConfig"},
				{Check: checkParamNilCheckAdded, File: "pkg/svc/guard.go", Symbol: "NewlyAdded"},
				{Check: checkParamNilCheckAdded, File: "pkg/svc/guard.go", Symbol: "NewVoid"},
				{Check: checkParamNilCheckAdded, File: "pkg/svc/guard.go", Symbol: "NewChild"},
				{Check: checkParamNilCheckAdded, File: "pkg/svc/guard.go", Symbol: "Init"},
				{Check: checkParamNilCheckAdded, File: "pkg/svc/guard.go", Symbol: "Init"},
				{Check: checkParamNilCheckAdded, File: "pkg/svc/guard.go", Symbol: "Init"},
			},
		},
		// Nil checks inside test helpers and test files emit zero param_nil_check_added findings.
		{
			name: "test files do not trigger param_nil_check_added",
			targetFiles: map[string]string{
				"pkg/svc/svc.go": "package svc\n",
				"pkg/svc/svc_test.go": `package svc

import "testing"

func assertNode(t *testing.T, got *int) {
	if got == nil {
		t.Fatal("got nil")
	}
}
`,
			},
			baseFiles:    map[string]string{"pkg/svc/svc_test.go": "package svc\n"},
			changedFiles: []string{"pkg/svc/svc_test.go"},
			changedLines: map[string]map[int]struct{}{"pkg/svc/svc_test.go": {6: {}}},
			want:         nil,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			repoRoot := t.TempDir()
			writeRepoFiles(t, repoRoot, tc.targetFiles)
			req := rule.AdvisoryRequest{
				RepoRoot:     repoRoot,
				ChangedFiles: tc.changedFiles,
				ChangedLines: tc.changedLines,
				ReadBaseFile: func(rel string) ([]byte, bool, error) {
					s, ok := tc.baseFiles[rel]
					return []byte(s), ok, nil
				},
			}

			items, _, err := NewProvider().Evaluate(context.Background(), req)

			if err != nil {
				t.Fatalf("Evaluate() unexpected error: %v", err)
			}
			assertAdvisorySnapshots(t, items, tc.want)
			if len(items) == 0 {
				return
			}
			if tc.wantFirstEvid != nil {
				if diff := cmp.Diff(tc.wantFirstEvid, items[0].Evidence); diff != "" {
					t.Errorf("Evidence mismatch (-want +got):\n%s", diff)
				}
			}
			if tc.wantReviewPrompt && items[0].ReviewPrompt == "" {
				t.Errorf("ReviewPrompt = empty, want non-empty")
			}
		})
	}
}

// TestAnalyzeGoParamNilCheckScopingAndBaselines verifies shadowing, reassignment, loop mutation, branch isolation, and per-key baseline crediting.
func TestAnalyzeGoParamNilCheckScopingAndBaselines(t *testing.T) {
	testCases := []struct {
		name         string
		targetFiles  map[string]string
		baseFiles    map[string]string
		changedFiles []string
		changedLines map[string]map[int]struct{}
		want         []advisoryCheckSnapshot
	}{
		// Lexical shadowing (if-init, range, and FuncLit params) suppresses false positives while unshadowed outer params inside FuncLit still trigger.
		{
			name: "shadowed names ignored while unshadowed closure capture triggers",
			targetFiles: map[string]string{
				"pkg/svc/scope.go": `package svc

type Node struct{}

func lookup() *Node { return nil }
func inspect(fn func(*Node) bool) { _ = fn }

func Walk(p *Node, items []*Node, outer *Node) {
	if p := lookup(); p == nil {
		return
	}
	for _, p := range items {
		if p == nil {
			continue
		}
	}
	inspect(func(p *Node) bool {
		if p == nil {
			return false
		}
		if outer == nil {
			return false
		}
		return true
	})
}
`,
			},
			baseFiles:    map[string]string{"pkg/svc/scope.go": "package svc\n"},
			changedFiles: []string{"pkg/svc/scope.go"},
			changedLines: map[string]map[int]struct{}{"pkg/svc/scope.go": {9: {}, 13: {}, 18: {}, 21: {}}},
			want:         []advisoryCheckSnapshot{{Check: checkParamNilCheckAdded, File: "pkg/svc/scope.go", Symbol: "Walk"}},
		},
		// Prior reassignment, address-taken out-params, and loop-condition cursor traversal emit zero findings while loop-body parameter defaults still trigger.
		{
			name: "reassignment address-of and loop cursors ignored while body param check triggers",
			targetFiles: map[string]string{
				"pkg/svc/flow.go": `package svc

type Node struct{ Next *Node }

func decode(dst **Node) { _ = dst }

func Traverse(cur *Node, head *Node, out *Node, cfg *Node) {
	cur = cur.Next
	if cur == nil {
		return
	}
	decode(&out)
	if out == nil {
		return
	}
	for head != nil {
		if true {
			head := &Node{}
			_ = head
		}
		head = head.Next
	}
	for c := cfg; c != nil; c = c.Next {
		_ = c
	}
	for i := 0; i < 2; i++ {
		if cfg == nil {
			cfg = &Node{}
		}
	}
}
`,
			},
			baseFiles:    map[string]string{"pkg/svc/flow.go": "package svc\n"},
			changedFiles: []string{"pkg/svc/flow.go"},
			changedLines: map[string]map[int]struct{}{"pkg/svc/flow.go": {9: {}, 13: {}, 16: {}, 23: {}, 27: {}}},
			want:         []advisoryCheckSnapshot{{Check: checkParamNilCheckAdded, File: "pkg/svc/flow.go", Symbol: "Traverse"}},
		},
		// Sibling if/else-if isolation keeps p unassigned in the else-if condition so else-if nil checks trigger.
		{
			name: "sibling branch reassignment does not mask else-if nil check",
			targetFiles: map[string]string{
				"pkg/svc/branch.go": `package svc

type Config struct{}

func Select(cond bool, p *Config) {
	if cond {
		p = &Config{}
	} else if p == nil {
		return
	}
}
`,
			},
			baseFiles:    map[string]string{"pkg/svc/branch.go": "package svc\n"},
			changedFiles: []string{"pkg/svc/branch.go"},
			changedLines: map[string]map[int]struct{}{"pkg/svc/branch.go": {8: {}}},
			want:         []advisoryCheckSnapshot{{Check: checkParamNilCheckAdded, File: "pkg/svc/branch.go", Symbol: "Select"}},
		},
		// Baseline crediting ignores untouched or reformatted legacy nil checks per function and key while catching new checks in the same or sibling functions.
		{
			name: "baseline credit prevents false positives and blocks cross-function laundering",
			targetFiles: map[string]string{
				"pkg/svc/merge.go": `package svc

type Node struct{}

func FuncA(prev *Node, patch *Node) {
	if prev == nil {
		return
	}
	if patch == nil {
		return
	}
}

func FuncB(extra *Node) {
	if extra == nil {
		return
	}
}
`,
			},
			baseFiles: map[string]string{
				"pkg/svc/merge.go": `package svc

type Node struct{}

func FuncA(prev *Node, patch *Node) {
	if prev == nil {
		return
	}
}

func FuncB(extra *Node) {
	if extra == nil {
		return
	}
	if extra == nil {
		return
	}
}
`,
			},
			changedFiles: []string{"pkg/svc/merge.go"},
			changedLines: map[string]map[int]struct{}{"pkg/svc/merge.go": {6: {}, 9: {}}},
			want:         []advisoryCheckSnapshot{{Check: checkParamNilCheckAdded, File: "pkg/svc/merge.go", Symbol: "FuncA"}},
		},
		// Removing a nil check in FuncA cannot launder a newly added nil check in FuncB.
		{
			name: "removing check in FuncA does not credit new check in FuncB",
			targetFiles: map[string]string{
				"pkg/svc/launder.go": `package svc

type Node struct{}

func FuncA(prev *Node) {}

func FuncB(extra *Node) {
	if extra == nil {
		return
	}
}
`,
			},
			baseFiles: map[string]string{
				"pkg/svc/launder.go": `package svc

type Node struct{}

func FuncA(prev *Node) {
	if prev == nil {
		return
	}
}

func FuncB(extra *Node) {}
`,
			},
			changedFiles: []string{"pkg/svc/launder.go"},
			changedLines: map[string]map[int]struct{}{"pkg/svc/launder.go": {8: {}}},
			want:         []advisoryCheckSnapshot{{Check: checkParamNilCheckAdded, File: "pkg/svc/launder.go", Symbol: "FuncB"}},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			repoRoot := t.TempDir()
			writeRepoFiles(t, repoRoot, tc.targetFiles)
			req := rule.AdvisoryRequest{
				RepoRoot:     repoRoot,
				ChangedFiles: tc.changedFiles,
				ChangedLines: tc.changedLines,
				ReadBaseFile: func(rel string) ([]byte, bool, error) {
					s, ok := tc.baseFiles[rel]
					return []byte(s), ok, nil
				},
			}

			items, _, err := NewProvider().Evaluate(context.Background(), req)

			if err != nil {
				t.Fatalf("Evaluate() unexpected error: %v", err)
			}
			assertAdvisorySnapshots(t, items, tc.want)
		})
	}
}
