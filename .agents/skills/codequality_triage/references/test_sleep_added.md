# `test_sleep_added`

## Why This Rule Exists

Fixed `time.Sleep` calls slow down test suites and create timing-dependent flakes whenever CI runners run under heavy load.

## Common Causes and How to Respond

### Waiting for goroutines, timers, or timeouts to settle

Use `testing/synctest` (`synctest.Test` + `synctest.Wait`) with channel synchronization so virtual time and goroutine blocking behave deterministically:

```go
synctest.Test(t, func(t *testing.T) {
  done := make(chan struct{})
  go func() {
    defer close(done)
    worker.Run(ctx)
  }()

  synctest.Wait()
  cancel()
  <-done
})
```

### Waiting for asynchronous production work without a virtual clock

Expose a channel signal, completion callback, or injectable clock via a `*With(deps)` seam and await completion directly.

### Real OS or external subprocess boundary outside `synctest`

Prefer a short `time.Ticker` bounded by `context.WithTimeout` over fixed sleeps; if a real external boundary genuinely requires a bounded wait, **Retain** the advisory and document the external constraint briefly.

## Verification

- Run `make qa-fast-advisory BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.
