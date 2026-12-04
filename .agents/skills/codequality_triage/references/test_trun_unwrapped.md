# `test_trun_unwrapped`

- **Category**: Diff Advisory (`ADVISORY`, runs in `qa-fast-advisory`)
- **Scope**: Go `Test*` functions in `*_test.go` compared against the base revision
- **Threshold / Trigger**: Fewer `t.Run` calls in a `Test*` function accompanied by higher top-level `Test*` body cognitive complexity (excluding table-driven subtest consolidation)

## What This Rule Checks

Detects edits that unwrap `t.Run` subtests inline into the enclosing `Test*` body, which can shift complexity out of `trun_cognitive` and obscure individual scenario failure reporting.

## General Remediation Techniques

1. **Keep focused `t.Run` subtests with table-driven literal expectations**: Structure uniform scenarios in `testCases := []struct{...}` with explicit literal `want` fields so each `t.Run` body stays naturally under `trun_cognitive <= 11`.
2. **Split distinct behaviors into dedicated `Test*` functions**: When a test covers unrelated methods or contracts, promote each contract into its own concise `Test<Subject><Behavior>` function so failure output names the exact contract immediately.
3. **Keep subtest setup linear**: Extract shared fixture creation into a reusable `t.Helper()` builder shared across sibling tests so each subtest remains short and readable.

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Retain when a single-case wrapper `t.Run` was intentionally simplified into a dedicated single-behavior `Test*` function whose top-level complexity stays well within `test_entry_cognitive <= 15`, noting the cleanup briefly.

## Verification

- Run `make qa-fast BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.
