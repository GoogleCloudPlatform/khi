# `test_entry_cognitive`

## Why This Rule Exists

Accumulating branches and loops directly in a top-level `Test*`, `Benchmark*`, `Fuzz*`, or `Example*` body obscures which scenario broke on failure and weakens subtest isolation.

Simple single-condition `if ... { t.Fatalf/Errorf(...) }` assertion and fail-fast guards in `*_test.go` incur **zero** cognitive complexity, so `test_entry_cognitive` flags genuine top-level control-flow branching rather than linear assertion checks.

## Common Causes and How to Respond

### Multiple scenarios checked sequentially in one top-level body

Organize uniform scenarios into a declarative `testCases := []struct{...}` slice with focused `t.Run` subtests so each failure reports the exact failing case name.

### Unrelated behaviors bundled in one `Test*` function

Split each independent contract into its own top-level `Test<Subject>_<Behavior>` function instead of bundling unrelated `t.Run(...)` blocks inside a shell `Test*` function with no shared setup. Keep each test's setup -> act -> assert story linear and readable inside the test function using plain `if ... { t.Fatalf/Errorf(...) }` guards, and do **not** fragment a single test into single-caller stateful `*Harness` / `*Builder` structs or `must*` wrappers solely to satisfy cognitive limits (Goodharting).

Reserve `t.Helper()` functions for non-trivial fixture setup (such as servers, workbenches, archives, or fakes) or reusable structural comparison helpers shared across multiple tests, or move genuinely reusable fixtures to `pkg/testutil/...`. Keep short `for` + `if ... { t.Errorf(...) }` assertion loops, thin `cmp.Diff` wrappers, and `bool`-flag polarity-switching `assert*` helpers inline even when repeated across multiple tests.

### Subtests were unwrapped inline to work around `trun_cognitive`

Restore focused `t.Run` subtests (or separate `Test*` functions) with literal `want` structs and linear `cmp.Diff(tc.want, got)` assertions.

### External protocol or benchmark harness requirement

When an external harness constraint triggers a `HARD_LIMIT`, document it with `// CODEQUALITY_ALLOW(test_entry_cognitive, protocol): <reason>`. For a legacy `RATCHET_REGRESSION`, simplify until `after <= before`.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.
