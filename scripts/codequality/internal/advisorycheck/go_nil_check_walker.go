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
	"go/ast"
	"go/token"
	"maps"
)

type resolvedParamAlias struct {
	valid bool
	key   paramNilKey
}

type paramNilWalker struct {
	fset            *token.FileSet
	subject         string
	funcKey         string
	allowPanicGuard bool
	scopes          []map[string]int
	bindings        []paramNilKey
	reassigned      map[int]bool
	occurrences     []paramNilOccurrence
}

func newParamNilWalker(fset *token.FileSet, fd *ast.FuncDecl) *paramNilWalker {
	w := &paramNilWalker{
		fset:            fset,
		subject:         fd.Name.Name,
		funcKey:         funcDeclKey(fd),
		allowPanicGuard: isExportedConstructor(fd),
		scopes:          []map[string]int{make(map[string]int)},
		bindings:        make([]paramNilKey, 1), // Reserve index 0 as the sentinel for shadowed or untracked names.
		reassigned:      make(map[int]bool),
	}
	if fd.Recv != nil {
		w.bindParamFields(fd.Recv.List, paramKindReceiver, false)
	}
	if fd.Type != nil && fd.Type.Params != nil {
		w.bindParamFields(fd.Type.Params.List, paramKindParameter, true)
	}
	return w
}

func (w *paramNilWalker) bindParamFields(fields []*ast.Field, kind string, skipError bool) {
	for _, field := range fields {
		if skipError && isErrorTypeExpr(field.Type) {
			continue
		}
		for _, ident := range field.Names {
			w.bindCurrentScope(ident.Name, paramNilKey{kind: kind, ident: ident.Name})
		}
	}
}

func (w *paramNilWalker) bindCurrentScope(name string, key paramNilKey) {
	if name == "_" {
		return
	}
	id := len(w.bindings)
	w.bindings = append(w.bindings, key)
	w.scopes[len(w.scopes)-1][name] = id
}

func (w *paramNilWalker) bindShadow(name string) {
	if name == "_" {
		return
	}
	w.scopes[len(w.scopes)-1][name] = 0
}

func (w *paramNilWalker) pushScope() {
	w.scopes = append(w.scopes, make(map[string]int))
}

func (w *paramNilWalker) popScope() {
	w.scopes = w.scopes[:len(w.scopes)-1]
}

func (w *paramNilWalker) lookup(name string) (int, bool) {
	for i := len(w.scopes) - 1; i >= 0; i-- {
		if id, ok := w.scopes[i][name]; ok {
			return id, id > 0
		}
	}
	return 0, false
}

func (w *paramNilWalker) resolveActive(name string) (paramNilKey, bool) {
	id, ok := w.lookup(name)
	if !ok || w.reassigned[id] {
		return paramNilKey{}, false
	}
	return w.bindings[id], true
}

func (w *paramNilWalker) resolveActiveExpr(expr ast.Expr) (paramNilKey, bool) {
	id, ok := unwrapParenExpr(expr).(*ast.Ident)
	if !ok || id.Name == "_" || id.Name == "nil" {
		return paramNilKey{}, false
	}
	return w.resolveActive(id.Name)
}

func (w *paramNilWalker) markReassigned(name string) {
	if id, ok := w.lookup(name); ok {
		w.reassigned[id] = true
	}
}

func (w *paramNilWalker) recordNilCheck(pos token.Pos, key paramNilKey) {
	w.occurrences = append(w.occurrences, paramNilOccurrence{
		line:    w.fset.Position(pos).Line,
		subject: w.subject,
		funcKey: w.funcKey,
		key:     key,
	})
}

func (w *paramNilWalker) shadowFieldList(fields []*ast.Field) {
	for _, field := range fields {
		for _, ident := range field.Names {
			w.bindShadow(ident.Name)
		}
	}
}

func (w *paramNilWalker) walkStmtList(stmts []ast.Stmt) {
	for _, stmt := range stmts {
		w.walkStmt(stmt)
	}
}

func (w *paramNilWalker) walkNestedBlock(block *ast.BlockStmt) {
	w.pushScope()
	w.walkStmtList(block.List)
	w.popScope()
}

func (w *paramNilWalker) walkStmt(stmt ast.Stmt) {
	switch s := stmt.(type) {
	case *ast.BlockStmt:
		w.walkNestedBlock(s)
	case *ast.IfStmt:
		w.walkIfStmt(s)
	case *ast.ForStmt:
		w.walkForStmt(s)
	case *ast.RangeStmt:
		w.walkRangeStmt(s)
	case *ast.SwitchStmt:
		w.walkSwitchStmt(s)
	case *ast.TypeSwitchStmt:
		w.walkTypeSwitchStmt(s)
	case *ast.SelectStmt:
		w.walkSelectStmt(s)
	default:
		w.walkSimpleStmt(s)
	}
}

func (w *paramNilWalker) walkSimpleStmt(stmt ast.Stmt) {
	switch s := stmt.(type) {
	case *ast.AssignStmt:
		w.walkAssignStmt(s)
	case *ast.DeclStmt:
		w.walkDeclStmt(s)
	case *ast.ExprStmt:
		w.walkExpr(s.X)
	case *ast.ReturnStmt:
		w.walkExprs(s.Results)
	case *ast.DeferStmt:
		w.walkExpr(s.Call)
	case *ast.GoStmt:
		w.walkExpr(s.Call)
	case *ast.SendStmt:
		w.walkExpr(s.Chan)
		w.walkExpr(s.Value)
	case *ast.IncDecStmt:
		w.walkExpr(s.X)
		if id, ok := unwrapParenExpr(s.X).(*ast.Ident); ok && id.Name != "_" {
			w.markReassigned(id.Name)
		}
	case *ast.LabeledStmt:
		w.walkStmt(s.Stmt)
	}
}

func (w *paramNilWalker) walkIfStmt(stmt *ast.IfStmt) {
	w.pushScope()
	defer w.popScope()

	if stmt.Init != nil {
		w.walkStmt(stmt.Init)
	}
	if !(w.allowPanicGuard && isPanicOnlyNilGuard(stmt)) && stmt.Cond != nil {
		w.walkExpr(stmt.Cond)
	}
	var branches []func()
	if stmt.Body != nil {
		branches = append(branches, func() {
			w.walkNestedBlock(stmt.Body)
		})
	}
	if stmt.Else != nil {
		branches = append(branches, func() {
			w.walkStmt(stmt.Else)
		})
	}
	w.walkBranchedStmts(branches)
}

func (w *paramNilWalker) walkForStmt(stmt *ast.ForStmt) {
	w.pushScope()
	defer w.popScope()

	if stmt.Init != nil {
		w.walkStmt(stmt.Init)
	}
	if stmt.Cond != nil {
		saved := maps.Clone(w.reassigned)
		for name := range collectLoopMutatedNames(stmt) {
			w.markReassigned(name)
		}
		w.walkExpr(stmt.Cond)
		w.reassigned = saved
	}
	// Evaluate loop body and post without pre-marking mutated names so `if p == nil { p = ... }` inside the body is still caught.
	if stmt.Body != nil {
		w.walkNestedBlock(stmt.Body)
	}
	if stmt.Post != nil {
		w.walkStmt(stmt.Post)
	}
}

func (w *paramNilWalker) walkRangeStmt(stmt *ast.RangeStmt) {
	if stmt.X != nil {
		w.walkExpr(stmt.X)
	}
	w.pushScope()
	defer w.popScope()

	if stmt.Key != nil {
		w.bindRangeTarget(stmt.Key, stmt.Tok)
	}
	if stmt.Value != nil {
		w.bindRangeTarget(stmt.Value, stmt.Tok)
	}
	if stmt.Body != nil {
		w.walkNestedBlock(stmt.Body)
	}
}

func (w *paramNilWalker) bindRangeTarget(target ast.Expr, tok token.Token) {
	if id, ok := unwrapParenExpr(target).(*ast.Ident); ok && id.Name != "_" {
		if tok == token.DEFINE {
			w.bindShadow(id.Name)
		} else {
			w.markReassigned(id.Name)
		}
		return
	}
	w.walkExpr(target)
}

func (w *paramNilWalker) walkSwitchStmt(stmt *ast.SwitchStmt) {
	w.pushScope()
	defer w.popScope()

	if stmt.Init != nil {
		w.walkStmt(stmt.Init)
	}
	var tagKey paramNilKey
	var hasTag bool
	if stmt.Tag != nil {
		w.walkExpr(stmt.Tag)
		tagKey, hasTag = w.resolveActiveExpr(stmt.Tag)
	}
	if stmt.Body == nil {
		return
	}
	branches := make([]func(), 0, len(stmt.Body.List))
	for _, item := range stmt.Body.List {
		cc, ok := item.(*ast.CaseClause)
		if !ok {
			continue
		}
		branches = append(branches, func() {
			w.walkSwitchCase(cc, hasTag, tagKey)
		})
	}
	w.walkBranchedStmts(branches)
}

func (w *paramNilWalker) walkSwitchCase(cc *ast.CaseClause, hasTag bool, tagKey paramNilKey) {
	for _, expr := range cc.List {
		if hasTag && isNilIdent(expr) {
			w.recordNilCheck(expr.Pos(), tagKey)
		}
		w.walkExpr(expr)
	}
	w.pushScope()
	w.walkStmtList(cc.Body)
	w.popScope()
}

func (w *paramNilWalker) walkTypeSwitchStmt(stmt *ast.TypeSwitchStmt) {
	w.pushScope()
	defer w.popScope()

	if stmt.Init != nil {
		w.walkStmt(stmt.Init)
	}
	if stmt.Assign != nil {
		w.walkStmt(stmt.Assign)
	}
	if stmt.Body == nil {
		return
	}
	branches := make([]func(), 0, len(stmt.Body.List))
	for _, item := range stmt.Body.List {
		cc, ok := item.(*ast.CaseClause)
		if !ok {
			continue
		}
		branches = append(branches, func() {
			w.pushScope()
			w.walkStmtList(cc.Body)
			w.popScope()
		})
	}
	w.walkBranchedStmts(branches)
}

func (w *paramNilWalker) walkSelectStmt(stmt *ast.SelectStmt) {
	if stmt.Body == nil {
		return
	}
	branches := make([]func(), 0, len(stmt.Body.List))
	for _, item := range stmt.Body.List {
		cc, ok := item.(*ast.CommClause)
		if !ok {
			continue
		}
		branches = append(branches, func() {
			w.pushScope()
			if cc.Comm != nil {
				w.walkStmt(cc.Comm)
			}
			w.walkStmtList(cc.Body)
			w.popScope()
		})
	}
	w.walkBranchedStmts(branches)
}

func (w *paramNilWalker) walkBranchedStmts(branches []func()) {
	if len(branches) == 0 {
		return
	}
	baseReassigned := maps.Clone(w.reassigned)
	merged := maps.Clone(baseReassigned)
	for _, runBranch := range branches {
		w.reassigned = maps.Clone(baseReassigned)
		runBranch()
		maps.Copy(merged, w.reassigned)
	}
	w.reassigned = merged
}

func (w *paramNilWalker) walkAssignStmt(stmt *ast.AssignStmt) {
	w.walkExprs(stmt.Rhs)
	if stmt.Tok == token.DEFINE {
		aliases := w.resolvePositionalAliases(len(stmt.Lhs), stmt.Rhs)
		for i, lhs := range stmt.Lhs {
			if id, ok := unwrapParenExpr(lhs).(*ast.Ident); ok {
				w.bindResolvedIdent(id.Name, aliases[i])
			}
		}
		return
	}
	for _, lhs := range stmt.Lhs {
		if id, ok := unwrapParenExpr(lhs).(*ast.Ident); ok {
			if id.Name != "_" {
				w.markReassigned(id.Name)
			}
			continue
		}
		w.walkExpr(lhs)
	}
}

func (w *paramNilWalker) walkDeclStmt(stmt *ast.DeclStmt) {
	gd, ok := stmt.Decl.(*ast.GenDecl)
	if !ok || (gd.Tok != token.VAR && gd.Tok != token.CONST) {
		return
	}
	for _, spec := range gd.Specs {
		vs, ok := spec.(*ast.ValueSpec)
		if !ok {
			continue
		}
		w.walkExprs(vs.Values)
		aliases := w.resolvePositionalAliases(len(vs.Names), vs.Values)
		for i, ident := range vs.Names {
			w.bindResolvedIdent(ident.Name, aliases[i])
		}
	}
}

func (w *paramNilWalker) resolvePositionalAliases(targetCount int, rhs []ast.Expr) []resolvedParamAlias {
	aliases := make([]resolvedParamAlias, targetCount)
	if len(rhs) != targetCount {
		return aliases
	}
	for i, expr := range rhs {
		if key, ok := w.resolveActiveExpr(expr); ok {
			aliases[i] = resolvedParamAlias{valid: true, key: key}
		}
	}
	return aliases
}

func (w *paramNilWalker) bindResolvedIdent(name string, alias resolvedParamAlias) {
	if alias.valid {
		w.bindCurrentScope(name, alias.key)
		return
	}
	w.bindShadow(name)
}

func (w *paramNilWalker) walkFuncLit(fn *ast.FuncLit) {
	w.pushScope()
	defer w.popScope()

	if fn.Type != nil && fn.Type.Params != nil {
		w.shadowFieldList(fn.Type.Params.List)
	}
	if fn.Type != nil && fn.Type.Results != nil {
		w.shadowFieldList(fn.Type.Results.List)
	}
	if fn.Body != nil {
		saved := maps.Clone(w.reassigned)
		savedAllowPanicGuard := w.allowPanicGuard
		w.allowPanicGuard = false
		w.walkStmtList(fn.Body.List)
		w.reassigned = saved
		w.allowPanicGuard = savedAllowPanicGuard
	}
}

func (w *paramNilWalker) walkExprs(exprs []ast.Expr) {
	for _, expr := range exprs {
		w.walkExpr(expr)
	}
}

func (w *paramNilWalker) walkExpr(expr ast.Expr) {
	ast.Inspect(expr, w.inspectExprNode)
}

func (w *paramNilWalker) inspectExprNode(node ast.Node) bool {
	switch n := node.(type) {
	case *ast.FuncLit:
		w.walkFuncLit(n)
		return false
	case *ast.UnaryExpr:
		if n.Op == token.AND {
			if id, ok := unwrapParenExpr(n.X).(*ast.Ident); ok && id.Name != "_" {
				w.markReassigned(id.Name)
			}
		}
	case *ast.BinaryExpr:
		if identName, ok := matchNilComparisonIdent(n); ok {
			if key, active := w.resolveActive(identName); active {
				w.recordNilCheck(n.Pos(), key)
			}
		}
	}
	return true
}
