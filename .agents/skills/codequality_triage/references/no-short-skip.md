# `no-short-skip`

- **Category**: Blocking Convention (`MUSTFIX`)
- **Scope**: Go test files importing `"testing"`
- **Threshold / Trigger**: `0` `Skip`/`Skipf`/`SkipNow` calls or early returns inside `if testing.Short()`, `0` negated `!testing.Short()` guards, and `0` empty `if testing.Short() {} else { ... }` branches

## What This Rule Checks

Ensures Go tests run meaningful assertions under both `go test -short` (`make qa-fast-must`, `covcheck`, `mutcheck`) and full `go test ./...` runs. Scaling down iteration counts keeps `-short` fast while preserving full branch and lock coverage.

## General Remediation Techniques

1. **Declare full-strength defaults first, then scale down inside `if testing.Short()`**:

   ```go
   attempts, concurrency := 1000, 100
   if testing.Short() {
     attempts, concurrency = 5, 10
   }
   runConcurrentStoreAssertions(t, attempts, concurrency)
   ```

2. **Keep scaled bounds high enough to exercise every branch and lock path**: Choose `-short` counts (for example, `>= 2` goroutines or enough entries to trigger eviction/refill) so contention and boundary branches still execute under `-short`.
3. **Move live external-environment tests to opt-in build tags or explicit env checks**: For tests that require live GCP credentials or external clusters, gate them on the specific environment capability variable (such as `KHI_SKIP_CLOUD_LOGGING`) rather than `testing.Short()`.

## When to Retain or Escalate

- **Blocking resolution**: Refactor every flagged `testing.Short()` guard to scale parameters cleanly.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go`, `go test -short ./<pkg>/...`, and `go test -race -count=1 ./<pkg>/...`.
