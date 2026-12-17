# `go_refactor_safety/unannounced_behavior_or_lock_change`

## Why This Rule Exists

Unintended shifts in mutex ordering, lock scope, or error and fallback semantics during refactoring can cause deadlocks, data races, or silent regressions for callers.

## Common Causes and How to Respond

### Lock acquisition/release ordering or mutex scope shifted unintentionally

Restore the established lock ordering and scope, audit sibling methods touching the same mutex, and verify with `go test -race -count=1 ./<pkg>/...` (adding `testing/synctest` coverage for concurrent state transitions).

### Error wrapping, nil/empty returns, or fallback semantics changed silently

Restore the original contract unless the task explicitly calls for the change (or the removed branch was a speculative internal nil/empty check outside a documented contract), keeping caller-visible semantics stable across refactors.

### Intentional behavioral or locking improvement required by the task

Add targeted regression tests verifying the new contract, highlight the behavioral shift clearly in the PR description, and **Retain** the advisory citing the requirement.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --decisions --decisions-rules=go_refactor_safety` and `go test -race -count=1 ./<pkg>/...`.
