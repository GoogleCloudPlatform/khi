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
	"go/ast"
	"go/token"

	"github.com/GoogleCloudPlatform/khi/scripts/codequality/internal/rule"
)

var testFileStyleRules = []rule.RuleID{
	rule.RuleMultilineStringEscape,
	rule.RuleDeferUnlockBeforeLock,
	rule.RuleAAAPhaseComment,
	rule.RuleSameLineStatements,
}

type funcBodySpan struct {
	name  string
	start token.Pos
	end   token.Pos
}

func detectAAAPhaseComments(fset *token.FileSet, file *ast.File) []StyleIssue {
	bodies := collectFuncBodySpans(file)
	var issues []StyleIssue
	for _, cg := range file.Comments {
		if len(cg.List) != 1 {
			continue
		}
		comment := cg.List[0]
		if !rule.IsStandaloneAAAPhaseComment(comment.Text) {
			continue
		}
		subject := enclosingFuncName(bodies, comment.Pos(), comment.End())
		if subject == "" {
			continue
		}
		issues = append(issues, StyleIssue{
			Rule:    rule.RuleAAAPhaseComment,
			Line:    fset.Position(comment.Pos()).Line,
			Subject: subject,
			Reason:  rule.AAAPhaseCommentReason,
		})
	}
	return issues
}

func collectFuncBodySpans(file *ast.File) []funcBodySpan {
	var bodies []funcBodySpan
	for _, decl := range file.Decls {
		fd, ok := decl.(*ast.FuncDecl)
		if !ok || fd.Body == nil {
			continue
		}
		bodies = append(bodies, funcBodySpan{
			name:  fd.Name.Name,
			start: fd.Body.Lbrace,
			end:   fd.Body.Rbrace,
		})
	}
	return bodies
}

func enclosingFuncName(bodies []funcBodySpan, start token.Pos, end token.Pos) string {
	for _, body := range bodies {
		if start > body.start && end < body.end {
			return body.name
		}
	}
	return ""
}
