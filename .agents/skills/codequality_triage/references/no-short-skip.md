# `no-short-skip`

## Why This Rule Exists

Skipping tests when `-short` is active silently disables entire test suites during `make qa-fast`, `covcheck`, and `mutcheck`, letting regressions go unnoticed until full CI runs.

## Common Causes and How to Respond

### Stress or concurrency test skipped via `t.Skip*` or early `return` under `testing.Short()`

Declare full-strength defaults first and scale iteration or worker counts inside `if testing.Short() { ... }`, keeping bounds high enough to exercise every branch and lock contention path:

```go
func TestConcurrentStore(t *testing.T) {
  attempts, concurrency := 1000, 100
  if testing.Short() {
    attempts, concurrency = 5, 10
  }
  runConcurrentStoreAssertions(t, attempts, concurrency)
}
```

### Core test body guarded by `if !testing.Short() { ... }`

Invert the check so the test always executes, scaling only heavy parameters inside `if testing.Short() { ... }`.

### Unit test relies on slow real I/O or wall-clock waits

Replace slow external dependencies or sleeps with in-memory fakes or `testing/synctest` so the test completes quickly in both `-short` and full-strength runs.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go` and `go test -short -race -count=1 ./<pkg>/...`.
