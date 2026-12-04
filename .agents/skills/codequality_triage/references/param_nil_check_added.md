# `param_nil_check_added`

## Why This Rule Exists

In KHI's integrated monorepo, all internal callers are known (`backward-compatibility-policy`). Checking a receiver or parameter for `nil` signals to readers that `nil` is an intentionally supported input contract rather than a defensive fallback.

## Common Causes and How to Respond

### Speculative defensive nil guard added for internal callers

When all internal callers supply a valid non-nil receiver or parameter, delete the speculative `if x == nil` guard together with any nil-input unit tests written solely to cover it.

### Strict non-nil invariant needed at a constructor or entry boundary

Use a fail-fast `if dep == nil { panic("dep is required") }` guard so wiring mistakes fail immediately during startup or tests (fail-fast panic guards are already excluded from this advisory).

### `nil` is an intentional, caller-used contract

When `nil` carries real domain meaning (for example, an optional callback, optional `ReadBaseFile`, or optional `*token.FileSet`), keep the check, state the exact `nil` behavior in the function's GoDoc comment, test that documented behavior, and **Retain** the advisory citing the caller and GoDoc contract.

## Verification

- Run `make qa-fast-advisory BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.
