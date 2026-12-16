# `trun_cognitive`

## Why This Rule Exists

Branching logic inside `t.Run` bodies re-implements production behavior inside tests and hides assertion bugs behind conditional paths that may silently skip checks.

Simple single-condition `if ... { t.Fatalf/Errorf(...) }` assertion and fail-fast guards in `*_test.go` incur **zero** cognitive complexity (including inside loops and closures), so `trun_cognitive` specifically measures real control-flow branching (`if`/`else`, compound `&&`/`||` conditions, loops, `switch`).

## Common Causes and How to Respond

### One test table mixes unrelated behaviors via mode flags

When a `t.Run` body branches on several `tc.check*` or `tc.expectMode` flags, split each distinct contract into its own focused `Test<Subject><Behavior>` function so every table field applies to every case.

### Expected values are computed dynamically inside `t.Run`

Declare literal `want` structs directly in `testCases` and compare with a linear `cmp.Diff(tc.want, got)` check:

```go
if diff := cmp.Diff(tc.want, got); diff != "" {
  t.Errorf("Parse() mismatch (-want +got):\n%s", diff)
}
```

### Repeated inline fixture setup or assertion boilerplate

Keep each subtest's setup -> act -> assert story linear and readable inside `t.Run` using plain `if err != nil { t.Fatalf(...) }` and `if diff := cmp.Diff(...); diff != "" { t.Errorf(...) }` guards. Do **not** fragment a single test into single-caller stateful `*Harness` / `*Builder` structs or `must*` wrappers solely to satisfy `trun_cognitive` (Goodharting).

Reserve `t.Helper()` functions for non-trivial fixture setup (such as servers, workbenches, archives, or fakes) or reusable structural comparison helpers shared across multiple tests, or move genuinely reusable fixtures to `pkg/testutil/...`. Keep short `for` + `if ... { t.Errorf(...) }` assertion loops, thin `cmp.Diff` wrappers, and `bool`-flag polarity-switching `assert*` helpers inline inside `t.Run` even when repeated across multiple tests.

### External harness or protocol requirement

When an external harness forces branching inside `t.Run` and triggers a `HARD_LIMIT`, document it with `// CODEQUALITY_ALLOW(trun_cognitive, protocol): <reason>`. For a legacy `RATCHET_REGRESSION`, simplify until `after <= before`.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.
