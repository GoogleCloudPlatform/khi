# `test_entry_cognitive`

## Why This Rule Exists

Accumulating branches and loops directly in a top-level `Test*`, `Benchmark*`, `Fuzz*`, or `Example*` body obscures which scenario broke on failure and weakens subtest isolation.

## Common Causes and How to Respond

### Multiple scenarios checked sequentially in one top-level body

Organize uniform scenarios into a declarative `testCases := []struct{...}` slice with focused `t.Run` subtests so each failure reports the exact failing case name.

### Unrelated behaviors bundled in one `Test*` function

Split each independent contract into its own `Test<Subject><Behavior>` function so failure output identifies the broken behavior immediately, reserving `t.Helper()` builders for setup or assertions shared across multiple callers.

### Subtests were unwrapped inline to work around `trun_cognitive`

Restore focused `t.Run` subtests (or separate `Test*` functions) with literal `want` structs and linear `cmp.Diff(tc.want, got)` assertions.

### External protocol or benchmark harness requirement

When an external harness constraint triggers a `HARD_LIMIT`, document it with `// CODEQUALITY_ALLOW(test_entry_cognitive, protocol): <reason>`. For a legacy `RATCHET_REGRESSION`, simplify until `after <= before`.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.
