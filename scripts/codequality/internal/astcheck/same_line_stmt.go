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
	"cmp"
	"go/ast"
	"go/token"
	"slices"

	"github.com/GoogleCloudPlatform/khi/scripts/codequality/internal/rule"
)

const sameLineStatementsReason = "multiple statements start on the same line; place each statement on its own line"

func detectSameLineStatements(fset *token.FileSet, file *ast.File) []StyleIssue {
	bodies := collectFuncBodySpans(file)
	reportedLines := make(map[int]struct{})
	var issues []StyleIssue
	for node := range ast.Preorder(file) {
		block, ok := node.(*ast.BlockStmt)
		if !ok || len(block.List) < 2 {
			continue
		}
		issues = append(issues, collectBlockSameLineIssues(fset, block, bodies, reportedLines)...)
	}
	slices.SortFunc(issues, func(a, b StyleIssue) int {
		return cmp.Compare(a.Line, b.Line)
	})
	return issues
}

func collectBlockSameLineIssues(
	fset *token.FileSet,
	block *ast.BlockStmt,
	bodies []funcBodySpan,
	reportedLines map[int]struct{},
) []StyleIssue {
	seenLines := make(map[int]struct{}, len(block.List))
	var issues []StyleIssue
	for _, stmt := range block.List {
		line := fset.Position(stmt.Pos()).Line
		if _, exists := seenLines[line]; !exists {
			seenLines[line] = struct{}{}
			continue
		}
		if _, reported := reportedLines[line]; reported {
			continue
		}
		reportedLines[line] = struct{}{}
		issues = append(issues, StyleIssue{
			Rule:    rule.RuleSameLineStatements,
			Line:    line,
			Subject: cmp.Or(enclosingFuncName(bodies, stmt.Pos(), stmt.Pos()), "<file>"),
			Reason:  sameLineStatementsReason,
		})
	}
	return issues
}
