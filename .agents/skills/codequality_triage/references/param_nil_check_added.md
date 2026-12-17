# `param_nil_check_added`

## Why This Rule Exists

In KHI's integrated monorepo, all internal callers are known (`backward-compatibility-policy`). Checking a receiver or parameter for `nil` signals to readers that `nil` is an intentionally supported input contract rather than a defensive fallback.

## Common Causes and How to Respond

### Speculative defensive nil guard added for internal callers

When all internal callers supply a valid non-nil receiver or parameter, delete the speculative `if x == nil` guard together with any nil-input unit tests written solely to cover it. Do **not** convert it into `if x == nil { panic(...) }` (or add `// Panics if x is nil.` to GoDoc) just to keep the guard—doing so on internal helpers, methods, unexported `new*` constructors, or immediately dereferenced parameters still violates `go_code_quality/excessive_defensive_checks` and triggers this advisory.

### Strict non-nil invariant needed in an exported `New*` constructor

Only when an exported `New*` constructor (no receiver) stores a required dependency whose `nil` would otherwise cause a delayed failure in a later method or goroutine, a fail-fast `if dep == nil { panic("dep is required") }` guard at the top level of that constructor is acceptable (and excluded from this advisory). Avoid adding `panic` guards inside closures, methods, unexported `new*` functions, or functions that dereference the argument immediately.

### `nil` is an intentional, caller-used contract

When `nil` carries real domain meaning (for example, an optional callback, optional `ReadBaseFile`, or optional `*token.FileSet`), keep the check, state the exact `nil` behavior in the function's GoDoc comment, test that documented behavior, and **Retain** the advisory citing the caller and GoDoc contract.

## Verification

- Run `make qa-fast-advisory BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.
