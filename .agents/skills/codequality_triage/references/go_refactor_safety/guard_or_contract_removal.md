# `go_refactor_safety/guard_or_contract_removal`

## Why This Rule Exists

Removing pre-existing boundary checks, lookup guards, error paths, or slice/map capacity pre-allocations during refactoring can introduce silent panics, behavioral regressions, or avoidable allocations.

## Common Causes and How to Respond

### Legitimate pre-existing boundary, lookup, or error guard removed

Restore the removed guard (`n == 0`, empty-slice check, map lookup `ok`, `res != nil`, or error return) and add a targeted unit test exercising that boundary when helpful.

### Slice or map capacity pre-allocation simplified away

Restore `make([]T, 0, len(items))` or `make(map[K]V, len(items))` pre-allocation hints to keep allocation performance intact.

### Removed branch was provably unreachable or a speculative internal nil fallback

Confirm every internal caller enforces the upstream invariant (or that the removed check was a speculative nil fallback outside `backward-compatibility-policy`), document non-obvious invariants in GoDoc, and **Retain** the removal citing the verified caller invariant concisely.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --decisions --decisions-rules=go_refactor_safety` and `go test -race -count=1 ./<pkg>/...`.
