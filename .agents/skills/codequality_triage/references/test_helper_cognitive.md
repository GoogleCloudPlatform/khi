# `test_helper_cognitive`

## Why This Rule Exists

Complex helper functions inside `*_test.go` turn into untested production code that can hide fixture bugs and make test failures difficult to diagnose.

Simple single-condition `if ... { t.Fatalf/Errorf(...) }` assertion and fail-fast guards in `*_test.go` incur **zero** cognitive complexity, so this rule specifically flags genuine control-flow branching (`if`/`else`, compound `&&`/`||` conditions, loops, `switch`) inside test helpers.

## Common Causes and How to Respond

### Linear sequence of fallible setup calls or assertions

Do **not** wrap plain `if err != nil { t.Fatalf(...) }` or `if got != want { t.Errorf(...) }` checks in `must*` wrappers or single-caller stateful error-latching `*Harness` / `*Builder` structs. Because simple single-condition test assertion guards already cost 0 cognitive complexity, fragmenting a single test into single-caller stateful structs or `must*` wrappers solely to satisfy cognitive limits is **prohibited** (Goodharting).

Keep each test's setup -> act -> assert story linear and readable directly inside the test function. Reserve `t.Helper()` functions for non-trivial fixture setup (such as servers, workbenches, archives, or fakes) or reusable structural comparison helpers shared across multiple tests; keep short `for` + `if ... { t.Errorf(...) }` assertion loops, thin `cmp.Diff` wrappers, and `bool`-flag polarity-switching `assert*` helpers inline even when repeated across multiple tests.

### One helper handles many optional modes via flags

Split the multi-mode helper into small, single-purpose `t.Helper()` fixture builders shared across multiple tests and named after the exact fixture state each creates (for example, `newEmptyStore`, `newPopulatedStore`).

### Reusable test infrastructure grew genuinely complex

Move genuinely reusable fixtures, harnesses, or fakes into a dedicated tested package (such as `pkg/testutil/...`) and add unit tests verifying the helper's own edge cases.

### External protocol or harness constraint

When an external protocol requires a complex test harness and triggers a `HARD_LIMIT`, document it with `// CODEQUALITY_ALLOW(test_helper_cognitive, protocol): <reason>`. For a legacy `RATCHET_REGRESSION`, simplify until `after <= before`.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.
