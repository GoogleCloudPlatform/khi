# `test_removed`

- **Category**: Diff Advisory (`ADVISORY`, runs in `qa-fast-advisory`)
- **Scope**: Go `*_test.go` and TypeScript `*.spec.ts` files compared against the base revision
- **Threshold / Trigger**: A pre-existing Go `Test*` function, Jasmine `it(...)` spec, or entire test file is absent from the target revision outside an unambiguous same-package verbatim move

## What This Rule Checks

Compares test functions and specs against the base revision to surface deleted tests, deleted test files, or gratuitous `Test*` / `it(...)` renames that may drop regression coverage.

## General Remediation Techniques

1. **Restore accidentally dropped tests or original names**: Keep pre-existing passing `Test*` and `it(...)` names intact and add new targeted cases alongside them in place.
2. **Preserve exact function names when relocating tests within a package**: Moving a Go `Test*` verbatim to a sibling file in the same package (such as `*_integration_test.go`) preserves move credit and keeps regression history clear.
3. **Update test call sites for refactored APIs directly**: When a production function is renamed or consolidated per `backward-compatibility-policy`, adapt the existing test in place to verify the updated symbol and contract.

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Retain when the test was intentionally replaced by an equivalent or stronger test for a planned API rename/consolidation, and note the replacement test name concisely in review.
- **Ask User (`NEEDS_USER_APPROVAL`)**: Whenever removing a pre-existing test case or test file from `main` is required, pause and ask the user for explicit approval first.

## Verification

- Run `make qa-fast-advisory BASE=<BASE_REV>` and run the package test suite (`go test -race -count=1 ./<pkg>/...` or `make test-web`).
