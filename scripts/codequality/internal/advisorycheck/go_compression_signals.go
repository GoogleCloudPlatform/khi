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
	"unicode/utf8"

	"github.com/GoogleCloudPlatform/khi/scripts/codequality/internal/astcheck"
	"github.com/GoogleCloudPlatform/khi/scripts/codequality/internal/rule"
)

const (
	minSingleLineCompositeLitElts    = 3
	maxSingleLineCompositeLitLineLen = 180
	minCompoundTestAssertOrOps       = 3

	singleLineCompositeLitPrompt = "Format large composite literals across multiple lines (one field or element per line) so diffs and fields stay easy to scan."
	compoundTestAssertSummary    = "compound test assertion combines 4 or more conditions with ||"
	compoundTestAssertPrompt     = "Split independent test checks into separate if statements (or compare whole structs with cmp.Diff) so failure messages pinpoint the exact mismatch."
)

type singleLineCompositeLitHit struct {
	line      int
	subject   string
	funcKey   string
	elemCount int
	lineLen   int
}

type compositeLitCollector struct {
	fset        *token.FileSet
	sourceLines []string
	seenLines   map[int]struct{}
	hits        []singleLineCompositeLitHit
}

func (c *compositeLitCollector) collect(root ast.Node, subject string, funcKey string) {
	for node := range ast.Preorder(root) {
		lit, ok := node.(*ast.CompositeLit)
		if !ok || len(lit.Elts) < minSingleLineCompositeLitElts {
			continue
		}
		startLine := c.fset.PositionFor(lit.Lbrace, false).Line
		if startLine != c.fset.PositionFor(lit.Rbrace, false).Line {
			continue
		}
		lineLen := utf8.RuneCountInString(strings.TrimSpace(c.sourceLines[startLine-1]))
		if lineLen <= maxSingleLineCompositeLitLineLen {
			continue
		}
		if _, reported := c.seenLines[startLine]; reported {
			continue
		}
		c.seenLines[startLine] = struct{}{}
		c.hits = append(c.hits, singleLineCompositeLitHit{
			line:      startLine,
			subject:   subject,
			funcKey:   funcKey,
			elemCount: len(lit.Elts),
			lineLen:   lineLen,
		})
	}
}

func collectFileSingleLineCompositeLitCounts(fset *token.FileSet, file *ast.File, src []byte) map[string]int {
	hits := collectFileSingleLineCompositeLits(fset, file, src)
	counts := make(map[string]int, len(hits))
	for _, hit := range hits {
		counts[hit.funcKey]++
	}
	return counts
}

func detectGoSingleLineCompositeLits(
	targetFset *token.FileSet,
	targetFile *ast.File,
	baseCounts map[string]int,
	in goFileInput,
) []rule.QAItem {
	if isSkippedCompressionFile(in.relPath, targetFile) {
		return nil
	}
	hits := collectFileSingleLineCompositeLits(targetFset, targetFile, in.targetSrc)
	entries := make([]keyedDiffEntry[string, singleLineCompositeLitHit], 0, len(hits))
	for _, hit := range hits {
		entries = append(entries, keyedDiffEntry[string, singleLineCompositeLitHit]{
			line:  hit.line,
			key:   hit.funcKey,
			value: hit,
		})
	}
	selected, targetCounts := selectKeyedDiffExcess(entries, in.changedLines, baseCounts)
	var items []rule.QAItem
	for _, hit := range selected {
		summary := fmt.Sprintf("single-line composite literal has %d elements on a %d-character line", hit.elemCount, hit.lineLen)
		item := makeAdvisoryItem(checkSingleLineCompositeLit, in.relPath, hit.line, hit.subject, summary)
		item.Evidence = map[string]any{
			"element_count": hit.elemCount,
			"line_length":   hit.lineLen,
			"before_count":  baseCounts[hit.funcKey],
			"after_count":   targetCounts[hit.funcKey],
		}
		item.ReviewPrompt = singleLineCompositeLitPrompt
		items = append(items, item)
	}
	return items
}

func collectFileSingleLineCompositeLits(fset *token.FileSet, file *ast.File, src []byte) []singleLineCompositeLitHit {
	collector := &compositeLitCollector{
		fset:        fset,
		sourceLines: strings.Split(string(src), "\n"),
		seenLines:   make(map[int]struct{}),
	}
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Body == nil {
				continue
			}
			collector.collect(d.Body, d.Name.Name, funcDeclKey(d))
		case *ast.GenDecl:
			collector.collect(d, "<file>", "<file>")
		}
	}
	return collector.hits
}

func detectGoCompoundTestAsserts(
	targetFset *token.FileSet,
	targetFile *ast.File,
	baseFile *ast.File,
	in goFileInput,
) []rule.QAItem {
	if isSkippedCompressionFile(in.relPath, targetFile) {
		return nil
	}
	return detectCountedGoLineSignals(targetFset, targetFile, baseFile, in, countedLineSignalSpec{
		check:        checkCompoundTestAssert,
		summary:      compoundTestAssertSummary,
		reviewPrompt: compoundTestAssertPrompt,
		collectFunc:  collectFuncCompoundTestAsserts,
	})
}

// collectFuncCompoundTestAsserts collects if statements in fd combining at least 4 disjuncts with || before invoking a testing failure method.
// fset may be nil when counting baseline occurrences from a base-revision AST.
func collectFuncCompoundTestAsserts(fset *token.FileSet, fd *ast.FuncDecl) []lineSubject {
	var out []lineSubject
	testingParams := collectTestingParamNames(fd)
	key := funcDeclKey(fd)
	for node := range ast.Preorder(fd.Body) {
		ifStmt, ok := node.(*ast.IfStmt)
		if !ok || countTopLevelOrOps(ifStmt.Cond) < minCompoundTestAssertOrOps {
			continue
		}
		if !blockContainsTestingAssert(ifStmt.Body, testingParams) {
			continue
		}
		ln := 1
		if fset != nil {
			ln = fset.Position(ifStmt.Pos()).Line
		}
		out = append(out, lineSubject{
			line:    ln,
			subject: fd.Name.Name,
			funcKey: key,
		})
	}
	return out
}

func countTopLevelOrOps(expr ast.Expr) int {
	bin, ok := ast.Unparen(expr).(*ast.BinaryExpr)
	if !ok || bin.Op != token.LOR {
		return 0
	}
	return 1 + countTopLevelOrOps(bin.X) + countTopLevelOrOps(bin.Y)
}

func blockContainsTestingAssert(body *ast.BlockStmt, testingParams map[string]bool) bool {
	found := false
	ast.Inspect(body, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.FuncLit:
			return false
		case *ast.CallExpr:
			if isTestingMethodAssert(typed, testingParams) {
				found = true
			}
		}
		return !found
	})
	return found
}

func isSkippedCompressionFile(relPath string, file *ast.File) bool {
	return strings.HasPrefix(relPath, "testdata/") || strings.Contains(relPath, "/testdata/") || astcheck.IsGeneratedAST(file)
}
