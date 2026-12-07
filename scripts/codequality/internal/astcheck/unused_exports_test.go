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
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestCheckUnusedExports(t *testing.T) {
	testCases := []struct {
		name     string
		pkgsFlag string
		files    map[string]string
		want     []ConventionViolation
	}{
		{
			name:     "empty pkgs flag returns nil",
			pkgsFlag: " , ",
			files: map[string]string{
				"go.mod": "module example.com/testmod\n\ngo 1.24\n",
			},
			want: nil,
		},
		{
			name:     "detects unused exported decls and respects cross-pkg test generated and field selector boundaries",
			pkgsFlag: "./...",
			files: map[string]string{
				"go.mod": "module example.com/testmod\n\ngo 1.24\n",
				"pkg/a/a.go": `package a

const (
	UsedConst   = 1
	UnusedConst = 2
)

var (
	UsedVar       = "ok"
	UnusedVar     = "dead"
	UsedStructVar UsedType
)

type FieldOnlyType int

type UsedType struct {
	ShadowName FieldOnlyType
}

type ShadowName struct{}

type UnusedType struct{}

type TestOnlyType struct{}

type GeneratedUsedType struct{}

type unexportedType struct{}

func UsedFunc() FieldOnlyType {
	UsedType{}.UnusedMethodIgnored()
	_ = UsedStructVar.ShadowName
	return UsedConst
}

func unexportedFunc() {}

func UnusedFunc() {}

func (UsedType) UnusedMethodIgnored() {}
`,
				"pkg/a/a_test.go": `package a

import "testing"

func TestA(t *testing.T) {
	var _ TestOnlyType
}
`,
				"pkg/a/a_ext_test.go": `package a_test

import "testing"

func TestExt(t *testing.T) {
	UnusedConst := 1
	_ = UnusedConst
}
`,
				"pkg/a/zzz_gen.go": `package a

var GenRef GeneratedUsedType
var UnusedGenDecl = 1
`,
				"pkg/a/testdata/ignored.go": `package testdata

const IgnoredInTestdata = 1
`,
				"pkg/a/README.txt": "ignored non-Go file\n",
				"pkg/customdir/c.go": `package custompkg

const CustomVal = 1
`,
				"pkg/b/b.go": `package b

import (
	"example.com/testmod/pkg/a"
	"example.com/testmod/pkg/customdir"
	"example.com/testmod/tools/ext"
)

func UseA(x a.UsedType) int {
	_ = a.UsedVar
	_ = x.ShadowName
	_ = custompkg.CustomVal
	_ = ext.Call()
	return int(a.UsedFunc())
}
`,
				"cmd/app/main.go": `package main

import (
	"example.com/testmod/pkg/a"
	bpkg "example.com/testmod/pkg/b"
)

const ExportedInCmd = 1

func main() {
	_ = bpkg.UseA(a.UsedType{})
}
`,
				"pkg/generated/g.go": `package generated

type IgnoredGenerated int
`,
				"pkg/testutil/helper.go": `package testutil

type IgnoredTestutil int
`,
			},
			want: []ConventionViolation{
				{
					File:    "pkg/a/a.go",
					Line:    5,
					Column:  2,
					Rule:    RuleUnusedExportedDecl,
					Message: "exported const UnusedConst has no references in the repository",
				},
				{
					File:    "pkg/a/a.go",
					Line:    10,
					Column:  2,
					Rule:    RuleUnusedExportedDecl,
					Message: "exported var UnusedVar has no references in the repository",
				},
				{
					File:    "pkg/a/a.go",
					Line:    20,
					Column:  6,
					Rule:    RuleUnusedExportedDecl,
					Message: "exported type ShadowName has no references in the repository",
				},
				{
					File:    "pkg/a/a.go",
					Line:    22,
					Column:  6,
					Rule:    RuleUnusedExportedDecl,
					Message: "exported type UnusedType has no references in the repository",
				},
				{
					File:    "pkg/a/a.go",
					Line:    38,
					Column:  6,
					Rule:    RuleUnusedExportedDecl,
					Message: "exported func UnusedFunc has no references in the repository",
				},
			},
		},
		{
			name:     "detects unregistered task variables in _impl packages across selector forms",
			pkgsFlag: "./...",
			files: map[string]string{
				"go.mod": "module example.com/testmod\n\ngo 1.24\n",
				"pkg/core/task.go": `package core

func DefinePlain(name string) int { return len(name) }
func DefineTask[T any](name string) T { var z T; return z }
func DefinePairTask[K, V any](name string) K { var z K; return z }
func OtherHelper() int { return 0 }

var unexportedCoreTask = DefinePlain("core-internal")
`,
				"pkg/feature/impl/tasks.go": `package feature_impl

import "example.com/testmod/pkg/core"

func localHelper() int { return 0 }

var _ = core.DefinePlain("blank")
var nonCallVar = 1
var localCallVar = localHelper()
var nonDefineCall = core.OtherHelper()
var registeredTask = core.DefineTask[int]("reg")
var unregisteredPlain = core.DefinePlain("unreg-plain")
var unregisteredTask = core.DefineTask[int]("unreg")
var ExportedUnregisteredPair = core.DefinePairTask[int, string]("exp-unreg")

func Register() int {
	return registeredTask
}
`,
				"pkg/feature/impl/tasks_test.go": `package feature_impl

import "testing"

func TestTasks(t *testing.T) {
	_ = unregisteredPlain
	_ = unregisteredTask
	_ = ExportedUnregisteredPair
}
`,
				"cmd/app/main.go": `package main

import feature_impl "example.com/testmod/pkg/feature/impl"

func main() {
	_ = feature_impl.Register()
}
`,
			},
			want: []ConventionViolation{
				{
					File:    "pkg/feature/impl/tasks.go",
					Line:    12,
					Column:  5,
					Rule:    RuleUnregisteredImplTask,
					Message: "task variable unregisteredPlain in feature_impl is never referenced in production code (missing registration?)",
				},
				{
					File:    "pkg/feature/impl/tasks.go",
					Line:    13,
					Column:  5,
					Rule:    RuleUnregisteredImplTask,
					Message: "task variable unregisteredTask in feature_impl is never referenced in production code (missing registration?)",
				},
				{
					File:    "pkg/feature/impl/tasks.go",
					Line:    14,
					Column:  5,
					Rule:    RuleUnregisteredImplTask,
					Message: "task variable ExportedUnregisteredPair in feature_impl is never referenced in production code (missing registration?)",
				},
			},
		},
		{
			name:     "scopes reported violations by pkgs pattern while scanning internal and cross-package uses",
			pkgsFlag: "./pkg/a,./internal/...",
			files: map[string]string{
				"go.mod": "module example.com/testmod\n\ngo 1.24\n",
				"pkg/a/a.go": `package a

const UsedByB = 1
const UsedByInternal = 2
const UnusedInA = 3
`,
				"pkg/b/b.go": `package b

import "example.com/testmod/pkg/a"

var UnusedInB = a.UsedByB
`,
				"internal/foo/foo.go": `package foo

import "example.com/testmod/pkg/a"

var _ = a.UsedByInternal

const UnusedInInternal = 4
`,
			},
			want: []ConventionViolation{
				{
					File:    "internal/foo/foo.go",
					Line:    7,
					Column:  7,
					Rule:    RuleUnusedExportedDecl,
					Message: "exported const UnusedInInternal has no references in the repository",
				},
				{
					File:    "pkg/a/a.go",
					Line:    5,
					Column:  7,
					Rule:    RuleUnusedExportedDecl,
					Message: "exported const UnusedInA has no references in the repository",
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			root := writeConvFixtureRepo(t, tc.files)
			got, err := CheckUnusedExports(root, tc.pkgsFlag)
			if err != nil {
				t.Fatalf("CheckUnusedExports() error: %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("CheckUnusedExports() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestCheckUnusedExportsErrors(t *testing.T) {
	testCases := []struct {
		name  string
		setup func(t *testing.T) string
	}{
		{
			name: "missing go.mod returns error",
			setup: func(t *testing.T) string {
				return filepath.Join(t.TempDir(), "missing")
			},
		},
		{
			name: "invalid Go syntax returns parse error",
			setup: func(t *testing.T) string {
				return writeConvFixtureRepo(t, map[string]string{
					"go.mod":        "module example.com/broken\n\ngo 1.24\n",
					"pkg/broken.go": "package broken\nfunc (",
				})
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			root := tc.setup(t)
			if _, err := CheckUnusedExports(root, "./..."); err == nil {
				t.Errorf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

// TestAllUnusedExportRules verifies the deterministic list of exported Go unused-export rule identifiers.
func TestAllUnusedExportRules(t *testing.T) {
	want := []string{
		RuleUnregisteredImplTask,
		RuleUnusedExportedDecl,
	}

	got := AllUnusedExportRules()

	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("AllUnusedExportRules() mismatch (-want +got):\n%s", diff)
	}
}
