# `trun_cognitive`

## Why This Rule Exists

Branching logic inside `t.Run` bodies re-implements production behavior inside tests and hides assertion bugs behind conditional paths that may silently skip checks.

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

Extract shared setup into a reusable `t.Helper()` builder shared across sibling tests (preferring separate `Test*` functions over fragmenting a single test into single-caller wrappers), and move multi-line assertion comparisons into a clearly named `t.Helper()` assertion function.

### External harness or protocol requirement

When an external harness forces branching inside `t.Run` and triggers a `HARD_LIMIT`, document it with `// CODEQUALITY_ALLOW(trun_cognitive, protocol): <reason>`. For a legacy `RATCHET_REGRESSION`, simplify until `after <= before`.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.
