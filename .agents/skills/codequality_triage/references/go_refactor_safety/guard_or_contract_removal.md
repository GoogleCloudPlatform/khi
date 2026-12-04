# `go_refactor_safety/guard_or_contract_removal`

- **Category**: Semantic Decision Advisory (`ADVISORY`, defined in `scripts/codequality/rules/go_refactor_safety.yaml`)
- **Scope**: Touched Go production functions and methods (`changed_go_funcs` with diff hunks)
- **Threshold / Trigger**: Evaluated as `guard_or_contract_removed`

## What This Rule Checks

Inspects diff hunks of modified Go production functions to detect removed boundary checks, empty/nil guards, error-handling branches, or slice/map capacity pre-allocations (`make(..., 0, cap)`) that lack a verified invariant guarantee.

## General Remediation Techniques

1. **Restore legitimate pre-existing guards and error checks**: Put back removed boundary checks (`n == 0`, empty-slice guards, lookup `ok` / `res != nil` checks) and error returns, and add a focused unit test exercising the guarded case when useful.
2. **Restore capacity pre-allocations**: Keep `make([]T, 0, len(items))` and `make(map[K]V, len(items))` hints intact to preserve allocation efficiency.
3. **Document proven invariant guarantees when simplifying redundant checks**: When a removed check was genuinely superseded by an upstream construction invariant or type guarantee, verify every caller upholds the invariant and document it concisely in GoDoc or the PR review summary.

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Retain the removal when the eliminated branch was provably unreachable by construction or was a speculative internal nil fallback superseded by KHI's monorepo contract in `backward-compatibility-policy`, citing the verified caller invariant concisely.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --decisions --decisions-rules=go_refactor_safety` and `go test -race -count=1 ./<pkg>/...`.
