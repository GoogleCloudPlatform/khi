# `test_cases_reduced`

- **Category**: Diff Advisory (`ADVISORY`, runs in `qa-fast-advisory`)
- **Scope**: Go `*_test.go` and TypeScript `*.spec.ts` files compared against the base revision
- **Threshold / Trigger**: Fewer table elements and standalone `t.Run` subtests in a Go `Test*` function, or fewer `it(...)` specs in a TypeScript `*.spec.ts` file, relative to the base revision

## What This Rule Checks

Detects reductions in test case count inside modified Go test functions and TypeScript spec files so every pre-existing scenario remains verified across refactors.

## General Remediation Techniques

1. **Restore any accidentally dropped test cases**: Re-add every pre-existing table case, subtest, or spec from `main` so all previously covered scenarios remain active.
2. **Group same-polarity pre-existing inputs cleanly when consolidating**: When consolidating repeated vectors, place all pre-existing input vectors into a structured `inputs` slice inside the retained case and verify every output with `cmp.Diff(tc.want, got)` or `toEqual(...)`.
3. **Add new cases in place**: Keep pre-existing table rows intact and append new rows for newly added behavior or boundary conditions.

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Retain when a deleted production feature or branch legitimately eliminated obsolete cases and the user approved the scope change, documenting which cases became obsolete.
- **Ask User (`NEEDS_USER_APPROVAL`)**: Pause and ask the user for explicit approval before reducing pre-existing test cases from `main`.

## Verification

- Run `make qa-fast-advisory BASE=<BASE_REV>` and `go test -race -count=1 ./<pkg>/...` (or `make test-web`).
