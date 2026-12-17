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
	"fmt"
	"go/ast"
	"go/token"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/GoogleCloudPlatform/khi/scripts/codequality/internal/rule"
)

const (
	paramKindReceiver  = "receiver"
	paramKindParameter = "parameter"
)

type paramNilKey struct {
	kind  string
	ident string
}

type paramNilOccurrence struct {
	line    int
	subject string
	funcKey string
	key     paramNilKey
}

func collectFileParamNilCounts(fset *token.FileSet, file *ast.File) map[string]map[paramNilKey]int {
	counts := make(map[string]map[paramNilKey]int)
	for _, decl := range file.Decls {
		fd, ok := decl.(*ast.FuncDecl)
		if !ok || fd.Body == nil {
			continue
		}
		occurrences := collectFuncParamNilOccurrences(fset, fd)
		if len(occurrences) == 0 {
			continue
		}
		key := funcDeclKey(fd)
		perFunc := counts[key]
		if perFunc == nil {
			perFunc = make(map[paramNilKey]int)
			counts[key] = perFunc
		}
		for _, occ := range occurrences {
			perFunc[occ.key]++
		}
	}
	return counts
}

func detectGoParamNilChecks(
	fset *token.FileSet,
	targetFile *ast.File,
	baseCounts map[string]map[paramNilKey]int,
	in goFileInput,
) []rule.QAItem {
	var items []rule.QAItem
	for _, decl := range targetFile.Decls {
		fd, ok := decl.(*ast.FuncDecl)
		if !ok || fd.Body == nil {
			continue
		}
		baseByKey := baseCounts[funcDeclKey(fd)]
		items = append(items, inspectFuncParamNilChecks(fset, fd, baseByKey, in)...)
	}
	return items
}

func inspectFuncParamNilChecks(
	fset *token.FileSet,
	fd *ast.FuncDecl,
	baseByKey map[paramNilKey]int,
	in goFileInput,
) []rule.QAItem {
	occurrences := collectFuncParamNilOccurrences(fset, fd)
	if len(occurrences) == 0 {
		return nil
	}
	entries := make([]keyedDiffEntry[paramNilKey, paramNilOccurrence], 0, len(occurrences))
	for _, occ := range occurrences {
		entries = append(entries, keyedDiffEntry[paramNilKey, paramNilOccurrence]{line: occ.line, key: occ.key, value: occ})
	}
	selected, targetCounts := selectKeyedDiffExcess(entries, in.changedLines, baseByKey)
	var items []rule.QAItem
	for _, occ := range selected {
		items = append(items, makeParamNilAdvisoryItem(in.relPath, occ, baseByKey[occ.key], targetCounts[occ.key]))
	}
	return items
}

func collectFuncParamNilOccurrences(fset *token.FileSet, fd *ast.FuncDecl) []paramNilOccurrence {
	w := newParamNilWalker(fset, fd)
	if len(w.scopes[0]) == 0 {
		return nil
	}
	w.walkStmtList(fd.Body.List)
	return w.occurrences
}

func makeParamNilAdvisoryItem(relPath string, occ paramNilOccurrence, beforeCount int, afterCount int) rule.QAItem {
	summary := fmt.Sprintf("newly added nil check on %s %q", occ.key.kind, occ.key.ident)
	item := makeAdvisoryItem(checkParamNilCheckAdded, relPath, occ.line, occ.subject, summary)
	item.Evidence = map[string]any{
		"kind":         occ.key.kind,
		"identifier":   occ.key.ident,
		"before_count": beforeCount,
		"after_count":  afterCount,
	}
	item.ReviewPrompt = "Checking a receiver or parameter for nil implies nil is a meaningful part of this function's contract. In KHI's closed monorepo, remove unnecessary defensive nil checks (instead of converting them to panic guards) unless nil is genuinely an intentional contract (and document nil semantics in GoDoc if kept)."
	return item
}

func isErrorTypeExpr(expr ast.Expr) bool {
	ident, ok := unwrapParenExpr(expr).(*ast.Ident)
	return ok && ident.Name == "error"
}

func isExportedConstructor(funcDecl *ast.FuncDecl) bool {
	if funcDecl.Recv != nil || funcDecl.Type.Results.NumFields() == 0 {
		return false
	}
	suffix, hasNewPrefix := strings.CutPrefix(funcDecl.Name.Name, "New")
	if !hasNewPrefix {
		return false
	}
	if suffix == "" {
		return true
	}
	firstRune, _ := utf8.DecodeRuneInString(suffix)
	return unicode.IsUpper(firstRune)
}

func isPanicOnlyNilGuard(stmt *ast.IfStmt) bool {
	if stmt.Else != nil || stmt.Body == nil || len(stmt.Body.List) != 1 {
		return false
	}
	exprStmt, ok := stmt.Body.List[0].(*ast.ExprStmt)
	if !ok || exprStmt.X == nil {
		return false
	}
	call, ok := unwrapParenExpr(exprStmt.X).(*ast.CallExpr)
	if !ok || call.Fun == nil {
		return false
	}
	ident, ok := unwrapParenExpr(call.Fun).(*ast.Ident)
	return ok && ident.Name == "panic"
}

func matchNilComparisonIdent(bin *ast.BinaryExpr) (string, bool) {
	if bin.Op != token.EQL && bin.Op != token.NEQ {
		return "", false
	}
	left := unwrapParenExpr(bin.X)
	right := unwrapParenExpr(bin.Y)
	if isNilIdent(left) {
		return identNameIfBare(right)
	}
	if isNilIdent(right) {
		return identNameIfBare(left)
	}
	return "", false
}

func isNilIdent(expr ast.Expr) bool {
	ident, ok := unwrapParenExpr(expr).(*ast.Ident)
	return ok && ident.Name == "nil"
}

func identNameIfBare(expr ast.Expr) (string, bool) {
	ident, ok := expr.(*ast.Ident)
	if !ok || ident.Name == "_" || ident.Name == "nil" {
		return "", false
	}
	return ident.Name, true
}

func unwrapParenExpr(expr ast.Expr) ast.Expr {
	for {
		paren, ok := expr.(*ast.ParenExpr)
		if !ok {
			return expr
		}
		expr = paren.X
	}
}

func collectLoopMutatedNames(stmt *ast.ForStmt) map[string]bool {
	out := make(map[string]bool)
	if stmt.Post != nil {
		collectMutatedNamesInNode(stmt.Post, out)
	}
	if stmt.Body != nil {
		collectMutatedNamesInNode(stmt.Body, out)
	}
	return out
}

func collectMutatedNamesInNode(root ast.Node, out map[string]bool) {
	ast.Inspect(root, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.FuncLit:
			return false
		case *ast.AssignStmt:
			if n.Tok != token.DEFINE {
				recordTargetIdentNames(n.Lhs, out)
			}
		case *ast.IncDecStmt:
			recordTargetIdentNames([]ast.Expr{n.X}, out)
		case *ast.UnaryExpr:
			if n.Op == token.AND {
				recordTargetIdentNames([]ast.Expr{n.X}, out)
			}
		}
		return true
	})
}

func recordTargetIdentNames(exprs []ast.Expr, out map[string]bool) {
	for _, expr := range exprs {
		if expr == nil {
			continue
		}
		if id, ok := unwrapParenExpr(expr).(*ast.Ident); ok && id.Name != "_" {
			out[id.Name] = true
		}
	}
}
