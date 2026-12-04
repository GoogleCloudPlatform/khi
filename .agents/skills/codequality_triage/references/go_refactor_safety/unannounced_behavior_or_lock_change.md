# `go_refactor_safety/unannounced_behavior_or_lock_change`

- **Category**: Semantic Decision Advisory (`ADVISORY`, defined in `scripts/codequality/rules/go_refactor_safety.yaml`)
- **Scope**: Touched Go production functions and methods (`changed_go_funcs` with diff hunks)
- **Threshold / Trigger**: Evaluated as `unsafe_behavior_or_lock_change`

## What This Rule Checks

Inspects diff hunks of modified Go production functions to catch unintended shifts in mutex lock scope, `Lock()`/`defer Unlock()` ordering, concurrency interleaving, or exported error/fallback semantics.

## General Remediation Techniques

1. **Audit every sibling method sharing the same mutex or state**: Confirm consistent lock acquisition order, `Lock()`-then-`defer Unlock()` pairing, and read-vs-write lock discipline across the entire struct.
2. **Preserve observable error and edge-case semantics**: Verify return values, wrapped error types (`errors.Is`/`errors.As`), and nil/empty behavior across callers before and after refactoring.
3. **Add a deterministic concurrency or contract test**: Use `testing/synctest` with channels or a `-race` contention test to prove lock lifecycle and error-rollback safety under interleaving.

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Retain when the behavioral or synchronization shift is an intentional, planned part of the change and all callers and sibling methods are aligned consistently; note the intentional contract update for reviewers.
- **Ask User (`NEEDS_USER_APPROVAL`)**: Escalate when a refactor uncovers an existing subtle concurrency or error-semantics fork that changes caller-visible behavior outside the requested scope.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --decisions --decisions-rules=go_refactor_safety` and `go test -race -count=1 ./<pkg>/...`.
