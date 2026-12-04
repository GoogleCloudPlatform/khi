# `defer_unlock_before_lock`

- **Category**: Blocking AST (`MUSTFIX` / `RATCHET_REGRESSION`)
- **Scope**: Go production and test files (`*.go`, `*_test.go`)
- **Threshold / Trigger**: `0` occurrences of `defer x.Unlock()` or `defer x.RUnlock()` placed before `x.Lock()`, `x.RLock()`, `x.TryLock()`, or `x.TryRLock()` in the same block

## What This Rule Checks

Detects lock-ordering bugs where `defer mu.Unlock()` or `defer mu.RUnlock()` is registered before acquiring the mutex in the same block. Calling `Unlock` on an unlocked mutex causes an immediate runtime panic on early return or panic before acquisition.

## General Remediation Techniques

1. **Acquire the lock first, then immediately defer unlock**: Place `mu.Lock()` (or `mu.RLock()`) directly ahead of `defer mu.Unlock()` (or `defer mu.RUnlock()`):

   ```go
   s.mu.Lock()
   defer s.mu.Unlock()
   ```

2. **Guard `TryLock` before deferring unlock**: When using `TryLock()` or `TryRLock()`, confirm acquisition succeeds before registering `defer`:

   ```go
   if !s.mu.TryLock() {
     return false
   }
   defer s.mu.Unlock()
   ```

3. **Audit all sibling methods touching the same mutex**: Whenever fixing mutex/defer ordering in one method, inspect every other method in the type or file using that mutex so locking invariants stay consistent across the whole type.

## When to Retain or Escalate

- **Blocking resolution**: Fix every occurrence immediately; this rule accepts zero suppression directives.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.
