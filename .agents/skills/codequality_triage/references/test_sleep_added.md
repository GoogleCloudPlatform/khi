# `test_sleep_added`

- **Category**: Diff Advisory (`ADVISORY`, runs in `qa-fast-advisory`)
- **Scope**: Go `*_test.go` files
- **Threshold / Trigger**: Newly added `time.Sleep(...)` call exceeding the per-function base count

## What This Rule Checks

Detects newly added wall-clock `time.Sleep` calls in Go tests. Wall-clock sleeps slow down suites and introduce timing-dependent flakiness under CI load.

## General Remediation Techniques

1. **Use `testing/synctest` for clock, timer, and concurrency tests**: Run time- and goroutine-dependent logic inside `synctest.Test(t, func(t *testing.T) { ... })` with `synctest.Wait()` and channel synchronization (`time.Sleep` inside a `synctest` bubble advances virtual time instantaneously, and channel handshakes synchronize goroutines deterministically).
2. **Synchronize goroutines with channels or `sync.WaitGroup`**: Replace polling sleeps with explicit ready/done channels or `close(gate)` barriers that fire as soon as the target state is reached.
3. **Inject a clock or ticker interface when testing real-world boundaries**: Pass a deterministic fake clock or channel-backed tick provider via a `*With` helper or constructor dependency.

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Retain when `time.Sleep` runs inside a `testing/synctest` virtual-clock bubble (advancing synthetic time deterministically) or tests an OS-level real-time boundary (such as external subprocess timeout or real wall-clock TTL where virtual clocks apply only in-process), and note the exact reason briefly.

## Verification

- Run `make qa-fast-advisory BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=5 ./<pkg>/...`.
