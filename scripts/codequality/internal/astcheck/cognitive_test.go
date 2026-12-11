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
	"go/parser"
	"go/token"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/GoogleCloudPlatform/khi/scripts/codequality/internal/rule"
)

func parseFuncBodyForTest(t *testing.T, src string) (*token.FileSet, *ast.BlockStmt) {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "p.go", src, 0)
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}
	for _, d := range file.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok {
			return fset, fd.Body
		}
	}
	t.Fatal("no FuncDecl found")
	return nil, nil
}

func runComplexityAnalysis(fset *token.FileSet, body *ast.BlockStmt, subtestMode bool, isTest bool) ComplexitySummary {
	if subtestMode {
		return AnalyzeSubtestBlockComplexity(fset, body)
	}
	return AnalyzeBlockComplexity(fset, body, isTest)
}

func TestAnalyzeBlockComplexity(t *testing.T) {
	subtestFixture := `package p
import "testing"
func F(t *testing.T, a, b bool, check func(bool) bool) {
	if check(a && b) {
	}
	t.Run("nested", func(t *testing.T) {
		if a {
		}
	})
}`

	testCases := []struct {
		name        string
		src         string
		subtestMode bool
		isTest      bool
		want        ComplexitySummary
	}{
		{
			name: "nil body returns zero",
			src:  "package p\nfunc F()",
			want: ComplexitySummary{},
		},
		{
			name: "if else-if else nested bodies mixed bool ops and binary expr closure",
			src: `package p
func F(a, b, c bool, check func(bool) bool) int {
	if (a && b) || check(a || b) {
		return 1
	} else if a && b && c {
		if a {
			return 2
		}
	} else {
		if b {
			return 3
		}
	}
	return 1 + func() int {
		if c {
			return 4
		}
		return 0
	}()
}`,
			want: ComplexitySummary{
				Cognitive:  13,
				MaxNesting: 2,
				Hotspots: []rule.Hotspot{
					{Line: 3, Delta: 2, Summary: "+2 (mixed && / || sequence)"},
					{Line: 3, Delta: 1, Summary: "+1 (boolean operator sequence)"},
					{Line: 3, Delta: 1, Summary: "+1 (if)"},
					{Line: 5, Delta: 1, Summary: "+1 (boolean operator sequence)"},
					{Line: 5, Delta: 1, Summary: "+1 (else if)"},
					{Line: 6, Delta: 2, Summary: "+2 (nested if, depth=1)"},
					{Line: 9, Delta: 1, Summary: "+1 (else)"},
					{Line: 10, Delta: 2, Summary: "+2 (nested if, depth=1)"},
					{Line: 15, Delta: 2, Summary: "+2 (nested if, depth=1)"},
				},
			},
		},
		{
			name: "type-switch wrapping select wrapping for wrapping leaf if and unlabeled break",
			src: `package p
func F(x any, ch chan int, ok bool) {
	switch x.(type) {
	case int:
		select {
		case <-ch:
			for i := 0; i < 3; i++ {
				if ok {
					break
				}
			}
		}
	}
}`,
			want: ComplexitySummary{
				Cognitive:  10,
				MaxNesting: 4,
				Hotspots: []rule.Hotspot{
					{Line: 3, Delta: 1, Summary: "+1 (type switch)"},
					{Line: 5, Delta: 2, Summary: "+2 (nested select, depth=1)"},
					{Line: 7, Delta: 3, Summary: "+3 (nested for, depth=2)"},
					{Line: 8, Delta: 4, Summary: "+4 (nested if, depth=3)"},
				},
			},
		},
		{
			name: "leaf switch records nesting depth one",
			src: `package p
func F(v int) {
	switch v {
	case 1:
	}
}`,
			want: ComplexitySummary{
				Cognitive:  1,
				MaxNesting: 1,
				Hotspots: []rule.Hotspot{
					{Line: 3, Delta: 1, Summary: "+1 (switch)"},
				},
			},
		},
		{
			name: "leaf for records nesting depth one",
			src: `package p
func F() {
	for i := 0; i < 3; i++ {
	}
}`,
			want: ComplexitySummary{
				Cognitive:  1,
				MaxNesting: 1,
				Hotspots: []rule.Hotspot{
					{Line: 3, Delta: 1, Summary: "+1 (for)"},
				},
			},
		},
		{
			name: "range wrapping switch wrapping leaf type-switch and labeled continue",
			src: `package p
func F(xs []int, x any) {
outer:
	for _, v := range xs {
		switch v {
		case 1:
			switch x.(type) {
			case int:
				continue outer
			}
		}
	}
}`,
			want: ComplexitySummary{
				Cognitive:  7,
				MaxNesting: 3,
				Hotspots: []rule.Hotspot{
					{Line: 4, Delta: 1, Summary: "+1 (range)"},
					{Line: 5, Delta: 2, Summary: "+2 (nested switch, depth=1)"},
					{Line: 7, Delta: 3, Summary: "+3 (nested type switch, depth=2)"},
					{Line: 9, Delta: 1, Summary: "+1 (labeled continue)"},
				},
			},
		},
		{
			name: "leaf select and labeled goto",
			src: `package p
func F(ch chan int) {
	select {
	case <-ch:
		goto done
	default:
	}
done:
	return
}`,
			want: ComplexitySummary{
				Cognitive:  2,
				MaxNesting: 1,
				Hotspots: []rule.Hotspot{
					{Line: 3, Delta: 1, Summary: "+1 (select)"},
					{Line: 5, Delta: 1, Summary: "+1 (labeled goto)"},
				},
			},
		},
		{
			name: "leaf range loop",
			src: `package p
func F(xs []int) {
	for range xs {
	}
}`,
			want: ComplexitySummary{
				Cognitive:  1,
				MaxNesting: 1,
				Hotspots: []rule.Hotspot{
					{Line: 3, Delta: 1, Summary: "+1 (range)"},
				},
			},
		},
		{
			name: "leaf closure with unary wrapped three-way logical sequence",
			src: `package p
func F(a, b, c bool) {
	{
		fn := func() {
			ok := !(a && b && c)
			_ = ok
		}
		fn()
	}
}`,
			want: ComplexitySummary{
				Cognitive:  1,
				MaxNesting: 1,
				Hotspots: []rule.Hotspot{
					{Line: 5, Delta: 1, Summary: "+1 (boolean operator sequence)"},
				},
			},
		},
		{
			name:        "subtest mode skips nested t.Run but inspects non-subtest calls",
			subtestMode: true,
			src:         subtestFixture,
			want: ComplexitySummary{
				Cognitive:  2,
				MaxNesting: 1,
				Hotspots: []rule.Hotspot{
					{Line: 4, Delta: 1, Summary: "+1 (boolean operator sequence)"},
					{Line: 4, Delta: 1, Summary: "+1 (if)"},
				},
			},
		},
		{
			name:        "normal mode walks nested t.Run closure body",
			subtestMode: false,
			src:         subtestFixture,
			want: ComplexitySummary{
				Cognitive:  4,
				MaxNesting: 2,
				Hotspots: []rule.Hotspot{
					{Line: 4, Delta: 1, Summary: "+1 (boolean operator sequence)"},
					{Line: 4, Delta: 1, Summary: "+1 (if)"},
					{Line: 7, Delta: 2, Summary: "+2 (nested if, depth=1)"},
				},
			},
		},
		// Simple early-return if err != nil guards inside loops and closures cost flat +1 with no nesting depth increment.
		{
			name: "nested simple error-return guards cost flat one without inflating nesting",
			src: `package p
type state struct{ err error }
func F(xs []int, st *state, work func(int) error) error {
	for _, x := range xs {
		if err := work(x); err != nil {
			return err
		}
		if parseErr := work(x); nil != parseErr {
			return parseErr
		}
		if st.err != nil {
			return st.err
		}
	}
	return nil
}`,
			want: ComplexitySummary{
				Cognitive:  4,
				MaxNesting: 1,
				Hotspots: []rule.Hotspot{
					{Line: 4, Delta: 1, Summary: "+1 (range)"},
					{Line: 5, Delta: 1, Summary: "+1 (if err != nil guard)"},
					{Line: 8, Delta: 1, Summary: "+1 (if err != nil guard)"},
					{Line: 11, Delta: 1, Summary: "+1 (if err != nil guard)"},
				},
			},
		},
		// Multi-statement, else-branched, compound-condition, non-return, call-expression, or non-error nil checks keep full nesting penalties.
		{
			name: "non-guard error branches retain full nesting complexity",
			src: `package p
func F(xs []int, err, otherErr error, retry bool, val *int, logFn func(error), getErr func() error) error {
	for range xs {
		if err != nil {
			logFn(err)
			return err
		}
		if err != nil {
			return err
		} else {
			_ = val
		}
		if err != nil && retry {
			return err
		}
		if nil != val {
			return nil
		}
		if err != otherErr {
			return err
		}
		if getErr() != nil {
			return nil
		}
		if err != nil {
			continue
		}
	}
	return nil
}`,
			want: ComplexitySummary{
				Cognitive:  17,
				MaxNesting: 2,
				Hotspots: []rule.Hotspot{
					{Line: 3, Delta: 1, Summary: "+1 (range)"},
					{Line: 4, Delta: 2, Summary: "+2 (nested if, depth=1)"},
					{Line: 8, Delta: 2, Summary: "+2 (nested if, depth=1)"},
					{Line: 10, Delta: 1, Summary: "+1 (else)"},
					{Line: 13, Delta: 1, Summary: "+1 (boolean operator sequence)"},
					{Line: 13, Delta: 2, Summary: "+2 (nested if, depth=1)"},
					{Line: 16, Delta: 2, Summary: "+2 (nested if, depth=1)"},
					{Line: 19, Delta: 2, Summary: "+2 (nested if, depth=1)"},
					{Line: 22, Delta: 2, Summary: "+2 (nested if, depth=1)"},
					{Line: 25, Delta: 2, Summary: "+2 (nested if, depth=1)"},
				},
			},
		},
		// Closures nested inside an error-return guard's return expression still incur nesting depth beyond the guard.
		{
			name: "closure inside error-return guard preserves nested depth",
			src: `package p
func F(err error, flag bool, wrap func(func()) error) error {
	if err != nil {
		return wrap(func() {
			if flag {
			}
		})
	}
	return nil
}`,
			want: ComplexitySummary{
				Cognitive:  4,
				MaxNesting: 3,
				Hotspots: []rule.Hotspot{
					{Line: 3, Delta: 1, Summary: "+1 (if err != nil guard)"},
					{Line: 5, Delta: 3, Summary: "+3 (nested if, depth=2)"},
				},
			},
		},
		// Simple flat test assertion guards across all testing failure methods and receiver forms score zero in test mode.
		{
			name:   "test mode exempts simple assertion guards at top level and inside closures and loops",
			isTest: true,
			src: `package p
import "testing"
type holder struct {
	t  *testing.T
	b  *testing.B
	tb testing.TB
	T  *testing.T
	B  *testing.B
	TB testing.TB
}
func F(t *testing.T, b *testing.B, tb testing.TB, h holder, err error, got, want int, ok bool, xs []int, diffFn func(int, int) string) {
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != want {
		t.Errorf("got %d, want %d", got, want)
	}
	if diff := diffFn(want, got); diff != "" {
		t.Errorf("mismatch:\n%s", diff)
	}
	if !ok {
		t.Fatal("not ok")
	}
	if got < 0 {
		t.Error("negative")
	}
	if got == 99 {
		b.Fail()
	}
	if got == 100 {
		tb.FailNow()
	}
	if got == 1 {
		h.t.Errorf("h.t")
	}
	if got == 2 {
		h.b.Fatal("h.b")
	}
	if got == 3 {
		h.tb.Fatalf("h.tb")
	}
	if got == 4 {
		h.T.Error("h.T")
	}
	if got == 5 {
		h.B.Fail()
	}
	if got == 6 {
		h.TB.FailNow()
	}
	for _, x := range xs {
		if x != want {
			t.Errorf("x = %d, want %d", x, want)
		}
	}
	run := func() {
		if err != nil {
			t.Fatalf("closure error: %v", err)
		}
	}
	run()
}`,
			want: ComplexitySummary{
				Cognitive:  1,
				MaxNesting: 1,
				Hotspots: []rule.Hotspot{
					{Line: 51, Delta: 1, Summary: "+1 (range)"},
				},
			},
		},
		// Identical test assertion guards still incur full cognitive complexity and nesting depth in production mode.
		{
			name:   "production mode still scores test assertion guards normally",
			isTest: false,
			src: `package p
import "testing"
func F(t *testing.T, err error, got, want int, ok bool, xs []int, diffFn func(int, int) string) {
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != want {
		t.Errorf("got %d, want %d", got, want)
	}
	if diff := diffFn(want, got); diff != "" {
		t.Errorf("mismatch:\n%s", diff)
	}
	if !ok {
		t.Fatal("not ok")
	}
	for _, x := range xs {
		if x != want {
			t.Errorf("x = %d, want %d", x, want)
		}
	}
	run := func() {
		if err != nil {
			t.Fatalf("closure error: %v", err)
		}
	}
	run()
}`,
			want: ComplexitySummary{
				Cognitive:  9,
				MaxNesting: 2,
				Hotspots: []rule.Hotspot{
					{Line: 4, Delta: 1, Summary: "+1 (if)"},
					{Line: 7, Delta: 1, Summary: "+1 (if)"},
					{Line: 10, Delta: 1, Summary: "+1 (if)"},
					{Line: 13, Delta: 1, Summary: "+1 (if)"},
					{Line: 16, Delta: 1, Summary: "+1 (range)"},
					{Line: 17, Delta: 2, Summary: "+2 (nested if, depth=1)"},
					{Line: 22, Delta: 2, Summary: "+2 (nested if, depth=1)"},
				},
			},
		},
		// Subtest mode exempts simple assertion guards inside the entry body while skipping nested t.Run bodies.
		{
			name:        "subtest mode exempts simple assertion guards and skips nested t.Run",
			subtestMode: true,
			src: `package p
import "testing"
func F(t *testing.T, err error, flag bool) {
	if err != nil {
		t.Fatalf("failed: %v", err)
	}
	t.Run("nested", func(t *testing.T) {
		if flag {
		}
	})
}`,
			want: ComplexitySummary{},
		},
		// Compound boolean assertions, else/else-if branches, multi-statement bodies, non-assertion statements, non-testing receivers, and control loops still score full complexity in test mode.
		{
			name:   "test mode retains full complexity for real branching and non-simple guards",
			isTest: true,
			src: `package p
import "testing"
type logger interface{ Errorf(string, ...any) }
type svc struct{ log logger }
type httpLike interface{ Error(string) }
func F(t *testing.T, found, a, b, flag bool, got, want int, ch chan int, setup func(), check func(bool) bool, getT func() *testing.T, s svc, http httpLike) {
	if !found || got != want {
		t.Errorf("mismatch")
	}
	if !(a && b) {
		t.Errorf("negated compound")
	}
	if check(a && b) {
		t.Errorf("call compound")
	}
	if flag {
		t.Errorf("if-else")
	} else {
		setup()
	}
	if a {
		t.Errorf("branch a")
	} else if b {
		t.Errorf("branch b")
	}
	if flag {
		t.Errorf("multi-stmt")
		setup()
	}
	if flag {
	}
	if flag {
		setup()
	}
	if flag {
		t.Log("not failure")
	}
	if flag {
		http.Error("not testing ident")
	}
	if flag {
		s.log.Errorf("not testing field")
	}
	if flag {
		getT().Fatalf("not simple receiver")
	}
	if flag {
		<-ch
	}
	if flag {
		return
	}
	switch got {
	case 1:
	}
}`,
			want: ComplexitySummary{
				Cognitive:  20,
				MaxNesting: 1,
				Hotspots: []rule.Hotspot{
					{Line: 7, Delta: 1, Summary: "+1 (boolean operator sequence)"},
					{Line: 7, Delta: 1, Summary: "+1 (if)"},
					{Line: 10, Delta: 1, Summary: "+1 (boolean operator sequence)"},
					{Line: 10, Delta: 1, Summary: "+1 (if)"},
					{Line: 13, Delta: 1, Summary: "+1 (boolean operator sequence)"},
					{Line: 13, Delta: 1, Summary: "+1 (if)"},
					{Line: 16, Delta: 1, Summary: "+1 (if)"},
					{Line: 18, Delta: 1, Summary: "+1 (else)"},
					{Line: 21, Delta: 1, Summary: "+1 (if)"},
					{Line: 23, Delta: 1, Summary: "+1 (else if)"},
					{Line: 26, Delta: 1, Summary: "+1 (if)"},
					{Line: 30, Delta: 1, Summary: "+1 (if)"},
					{Line: 32, Delta: 1, Summary: "+1 (if)"},
					{Line: 35, Delta: 1, Summary: "+1 (if)"},
					{Line: 38, Delta: 1, Summary: "+1 (if)"},
					{Line: 41, Delta: 1, Summary: "+1 (if)"},
					{Line: 44, Delta: 1, Summary: "+1 (if)"},
					{Line: 47, Delta: 1, Summary: "+1 (if)"},
					{Line: 50, Delta: 1, Summary: "+1 (if)"},
					{Line: 53, Delta: 1, Summary: "+1 (switch)"},
				},
			},
		},
		// Nested closures and logical expressions inside init, condition closures, and assertion call arguments are still scored while the guard if itself stays zero cost.
		{
			name:   "test mode scores nested closures and logical ops inside guard init cond and args",
			isTest: true,
			src: `package p
import "testing"
func F(t *testing.T, a, b, flag bool, contains func(func() bool) bool, format func(func() string) string) {
	if ok := a && b; !ok {
		t.Fatalf("init logical op")
	}
	if !contains(func() bool { return a && b }) {
		t.Errorf("cond closure logical op")
	}
	if flag {
		t.Fatalf("arg logical=%v val=%s", a || b, format(func() string {
			if a {
				return "a"
			}
			return "b"
		}))
	}
}`,
			want: ComplexitySummary{
				Cognitive:  5,
				MaxNesting: 2,
				Hotspots: []rule.Hotspot{
					{Line: 4, Delta: 1, Summary: "+1 (boolean operator sequence)"},
					{Line: 7, Delta: 1, Summary: "+1 (boolean operator sequence)"},
					{Line: 11, Delta: 1, Summary: "+1 (boolean operator sequence)"},
					{Line: 12, Delta: 2, Summary: "+2 (nested if, depth=1)"},
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			fset, body := parseFuncBodyForTest(t, tc.src)
			got := runComplexityAnalysis(fset, body, tc.subtestMode, tc.isTest)
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("ComplexitySummary mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestIsSimpleTestAssertionGuardNilBody verifies a synthetic IfStmt with a nil Body returns false without panicking.
func TestIsSimpleTestAssertionGuardNilBody(t *testing.T) {
	stmt := &ast.IfStmt{Cond: &ast.Ident{Name: "ok"}}

	if got := isSimpleTestAssertionGuard(stmt); got {
		t.Errorf("isSimpleTestAssertionGuard(nil Body) = %v, want false", got)
	}
}
