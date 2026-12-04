# `test_stress_reduced`

## Why This Rule Exists

Lowering concurrency or iteration counts outside `testing.Short()` weakens race detection and contention coverage during full-strength CI runs.

## Common Causes and How to Respond

### Stress bounds lowered to speed up local runs

Restore full-strength defaults at the top of the test and place reduced—yet still contention-exercising—bounds inside `if testing.Short() { ... }`.

### Probabilistic retry loop replaced by deterministic synchronization

When `testing/synctest` and channel barriers replace a brute-force repetition loop while deterministically exercising the same concurrency interleavings, **Retain** the advisory and note the determinism upgrade in review.

### Original full-strength bound caused genuine CI timeouts

When the adjusted bound still exercises lock contention reliably under `-race` and prevents CI timeout flakes, **Retain** the advisory and record the runtime rationale briefly.

## Verification

- Run `make qa-fast-advisory BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.
