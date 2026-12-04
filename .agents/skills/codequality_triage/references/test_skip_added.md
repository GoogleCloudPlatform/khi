# `test_skip_added`

- **Category**: Diff Advisory (`ADVISORY`, runs in `qa-fast-advisory`)
- **Scope**: Go `*_test.go` (`t.Skip`, `t.Skipf`, `t.SkipNow` outside `if testing.Short()`) and TypeScript `*.spec.ts` (`xit`, `xdescribe`, `it.skip`, `describe.skip`)
- **Threshold / Trigger**: Newly added test skip call on changed lines exceeding the base count

## What This Rule Checks

Detects newly introduced skips in Go tests and Jasmine specs so failing or slow tests are fixed or scaled deterministically rather than silently bypassed.

## General Remediation Techniques

1. **Fix the underlying failure and run the test unconditionally**: Resolve the root cause in production or test setup and restore active execution (`it(...)` / active `Test*`).
2. **Use `if testing.Short()` parameter scaling for slow Go stress tests**: Declare full-strength defaults first and reduce iteration counts inside `if testing.Short() { ... }` so the test still executes under `-short`.
3. **Replace flaky external dependencies with deterministic fakes or seams**: Inject a local fake, `*With(deps)` seam, or `testing/synctest` clock so the test runs reliably offline in CI.

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Retain only when a Go test genuinely requires an optional live external environment (for example, a live Cloud Logging credential or OS-specific capability gated by an explicit env check) and document the exact precondition in the skip message and review notes.

## Verification

- Run `make qa-fast-advisory BASE=<BASE_REV>` and execute the affected Go or TypeScript test suite.
