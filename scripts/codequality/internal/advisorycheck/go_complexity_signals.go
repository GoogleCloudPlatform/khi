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

	"github.com/GoogleCloudPlatform/khi/scripts/codequality/internal/gotestutil"
	"github.com/GoogleCloudPlatform/khi/scripts/codequality/internal/rule"
)

const (
	minClosureSliceFuncLits    = 4
	minTRunUnwrapCognitiveGain = 2
)

func detectGoClosureSliceIndirection(
	targetFset *token.FileSet,
	targetFile *ast.File,
	baseFile *ast.File,
	in goFileInput,
) []rule.QAItem {
	return detectCountedGoLineSignals(targetFset, targetFile, baseFile, in, countedLineSignalSpec{
		check:        checkClosureSliceIndirection,
		summary:      "newly added slice/array literal of >=4 inline closures (possible cognitive-complexity evasion)",
		reviewPrompt: "Verify whether this closure slice is genuinely needed or wraps sequential checks to evade cognitive limits; in *_test.go use plain inline if ... { t.Fatalf/Errorf(...) } guards (0 cognitive cost) or a declarative []struct{...} table, and in production code use cohesive helpers, a []struct{...} table, or an error-latching struct.",
		collectFunc:  collectFuncClosureSliceLiterals,
	})
}

func collectFuncClosureSliceLiterals(fset *token.FileSet, fd *ast.FuncDecl) []lineSubject {
	var out []lineSubject
	if fd == nil || fd.Body == nil {
		return out
	}
	key := funcDeclKey(fd)
	for node := range ast.Preorder(fd.Body) {
		lit, ok := node.(*ast.CompositeLit)
		if !ok || !isClosureSliceLiteral(lit) {
			continue
		}
		ln := 1
		if fset != nil {
			ln = fset.Position(lit.Pos()).Line
		}
		out = append(out, lineSubject{line: ln, subject: fd.Name.Name, funcKey: key})
	}
	return out
}

func isClosureSliceLiteral(lit *ast.CompositeLit) bool {
	if lit == nil || lit.Type == nil {
		return false
	}
	if _, ok := ast.Unparen(lit.Type).(*ast.ArrayType); !ok {
		return false
	}
	funcLitCount := 0
	for _, elt := range lit.Elts {
		if _, ok := unwrapCompositeElementValue(elt).(*ast.FuncLit); ok {
			funcLitCount++
		}
	}
	return funcLitCount >= minClosureSliceFuncLits
}

func unwrapCompositeElementValue(expr ast.Expr) ast.Expr {
	if kv, ok := expr.(*ast.KeyValueExpr); ok {
		expr = kv.Value
	}
	return ast.Unparen(expr)
}

func compareGoTestTRunUnwrapped(
	relPath string,
	baseFn goTestFuncSummary,
	targetFn goTestFuncSummary,
) (rule.QAItem, bool) {
	if targetFn.totalRuns >= baseFn.totalRuns || isTableSubtestConsolidation(baseFn, targetFn) {
		return rule.QAItem{}, false
	}
	cognitiveGain := targetFn.entryCognitive - baseFn.entryCognitive
	if cognitiveGain <= 0 {
		return rule.QAItem{}, false
	}
	if cognitiveGain < minTRunUnwrapCognitiveGain && targetFn.entryAsserts <= baseFn.entryAsserts {
		return rule.QAItem{}, false
	}
	summary := fmt.Sprintf(
		"t.Run subtests reduced from %d to %d while Test* body cognitive complexity grew from %d to %d",
		baseFn.totalRuns, targetFn.totalRuns, baseFn.entryCognitive, targetFn.entryCognitive,
	)
	item := makeAdvisoryItem(checkTestTRunUnwrapped, relPath, targetFn.line, targetFn.name, summary)
	item.Evidence = map[string]any{
		"before_subtests":        baseFn.totalRuns,
		"after_subtests":         targetFn.totalRuns,
		"before_entry_cognitive": baseFn.entryCognitive,
		"after_entry_cognitive":  targetFn.entryCognitive,
	}
	item.ReviewPrompt = "Verify whether t.Run subtests were unwrapped inline into the Test* body to bypass trun_cognitive; keep focused table or shared-fixture t.Run subtests, or split independent t.Run blocks into separate top-level Test* functions."
	return item, true
}

func isTableSubtestConsolidation(baseFn goTestFuncSummary, targetFn goTestFuncSummary) bool {
	return targetFn.tableElems > baseFn.tableElems && targetFn.totalRuns > 0
}

func detectGoTestTRunShellWrappers(
	targetFset *token.FileSet,
	targetFile *ast.File,
	baseFile *ast.File,
	in goFileInput,
) []rule.QAItem {
	return detectCountedGoLineSignals(targetFset, targetFile, baseFile, in, countedLineSignalSpec{
		check:        checkTestTRunShellWrapper,
		summary:      "Test* function contains only standalone t.Run subtests with no shared setup or table loop",
		reviewPrompt: "Split each independent t.Run subtest into its own top-level Test<Subject>_<Behavior>(t *testing.T) function, or introduce genuine shared setup or a declarative testCases table when the subtests share a fixture or contract.",
		collectFunc:  collectFuncTRunShellWrapper,
	})
}

// collectFuncTRunShellWrapper reports fd when it contains only standalone t.Run calls; fset may be nil during baseline credit counting (defaulting the reported line to 1).
func collectFuncTRunShellWrapper(fset *token.FileSet, fd *ast.FuncDecl) []lineSubject {
	if !gotestutil.IsGoUnitTestFunc(fd) || !isTRunShellWrapperBody(fd) {
		return nil
	}
	ln := 1
	if fset != nil {
		ln = fset.Position(fd.Pos()).Line
	}
	return []lineSubject{{line: ln, subject: fd.Name.Name, funcKey: funcDeclKey(fd)}}
}

func isTRunShellWrapperBody(fd *ast.FuncDecl) bool {
	stmts := fd.Body.List
	if len(stmts) == 0 {
		return false
	}
	testingParams := make(map[string]bool)
	addTestingFieldParams(fd.Type.Params, testingParams)
	start := 0
	if isTestingParallelStmt(stmts[0], testingParams) {
		start = 1
	}
	if start >= len(stmts) {
		return false
	}
	for _, stmt := range stmts[start:] {
		if !isStandaloneTRunStmt(stmt, testingParams) {
			return false
		}
	}
	return true
}

func isTestingParallelStmt(stmt ast.Stmt, testingParams map[string]bool) bool {
	exprStmt, ok := stmt.(*ast.ExprStmt)
	if !ok {
		return false
	}
	call, ok := exprStmt.X.(*ast.CallExpr)
	if !ok || len(call.Args) != 0 {
		return false
	}
	sel, ok := unwrapCallFun(call.Fun).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Parallel" {
		return false
	}
	id, ok := ast.Unparen(sel.X).(*ast.Ident)
	return ok && testingParams[id.Name]
}

func isStandaloneTRunStmt(stmt ast.Stmt, testingParams map[string]bool) bool {
	exprStmt, ok := stmt.(*ast.ExprStmt)
	if !ok {
		return false
	}
	call, ok := exprStmt.X.(*ast.CallExpr)
	return ok && isRunSubtestCall(call) && isTestingRunCall(call, testingParams)
}

func countAllTestingRuns(fd *ast.FuncDecl) int {
	if fd == nil || fd.Body == nil {
		return 0
	}
	testingParams := collectTestingParamNames(fd)
	count := 0
	for node := range ast.Preorder(fd.Body) {
		call, ok := node.(*ast.CallExpr)
		if ok && isRunSubtestCall(call) && isTestingRunCall(call, testingParams) {
			count++
		}
	}
	return count
}

func countEntryTestingAsserts(fd *ast.FuncDecl) int {
	if fd == nil || fd.Body == nil {
		return 0
	}
	testingParams := collectTestingParamNames(fd)
	count := 0
	ast.Inspect(fd.Body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return node != nil
		}
		if isRunSubtestCall(call) && isTestingRunCall(call, testingParams) {
			return false
		}
		if isTestingMethodAssert(call, testingParams) {
			count++
			return false
		}
		if isCmpCallExpr(call) {
			count++
		}
		return true
	})
	return count
}
