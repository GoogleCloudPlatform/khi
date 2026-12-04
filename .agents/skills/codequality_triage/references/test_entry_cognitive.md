# `test_entry_cognitive`

- **Category**: Blocking AST (`MUSTFIX` / `RATCHET_REGRESSION`)
- **Scope**: Top-level bodies of `Test*`, `Benchmark*`, `Fuzz*`, and `Example*` functions in Go `*_test.go` (excluding nested `t.Run` / `b.Run` subtests)
- **Threshold / Trigger**: Cognitive complexity `<= 15` (legacy functions above `15` enforce `after <= before`)

## What This Rule Checks

Measures cognitive complexity directly inside a Go test entry function outside nested `t.Run`/`b.Run` subtests. Keeping entry bodies concise ensures unrelated scenarios stay separated into clear tests or table-driven subtests.

## General Remediation Techniques

1. **Split unrelated scenarios into separate `Test*` functions**: Place each distinct behavior or contract in its own `Test<Subject><Behavior>` function so failures pinpoint the exact scenario.
2. **Consolidate uniform scenarios into table-driven `t.Run` cases**: Move repeated setup-act-assert sequences into a `testCases := []struct{...}` slice executed via `for _, tc := range testCases { t.Run(tc.name, ...) }`.
3. **Extract reusable fixture builders for multi-step setup**: Move shared environment setup into a focused `t.Helper()` builder reused across sibling tests.

## When to Retain or Escalate

- **Blocking resolution**: Refactor compliant entry functions to `<= 15` and legacy functions to `after <= before`.
- **Permitted `HARD_LIMIT` directive categories**: `protocol` on `HARD_LIMIT` findings when an external fuzz or protocol entry contract requires richer top-level control flow. Legacy `RATCHET_REGRESSION` findings always require `after <= before`.
- **Ask User (`NEEDS_USER_APPROVAL`)**: Ask the user before deleting any pre-existing test case or renaming pre-existing `Test*` entry functions from `main` unless part of a planned refactor.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.
