# `go_code_quality/excessive_defensive_checks`

## Why This Rule Exists

KHI is a single application, not a library. Non-nil receivers/arguments and non-empty strings are the default across all internal code (exported and `New*` included); defensive `nil`/`""` checks and boilerplate `panic(...)` guards add dead branches and throwaway tests.

## Common Causes and How to Respond

### `unnecessary_panic_guard`

Remove `panic(...)` on `nil`, `""`, or empty collections (plus any test added only for it). Do not keep it by adding `// Panics if ...` to GoDoc.

### `unnecessary_nil_or_empty_guard`

Remove empty `if`, silent return, fallback, or synthetic error checks on `nil` receivers (`if a == nil`), `nil` params/fields, or `""` strings (plus any test added only for them). Validate once at the API or loaded-data boundary instead.

### `redundant_local_guard`

Remove checks already guaranteed by Go or local flow (`nil` slice/map before `len`/`range`/`append`/read, `len(xs) == 0` before a plain loop, duplicate checks, or right after `&T{}`/`make`/`new`).

### Valid boundary or optional value

Keep and **Retain** (with a one-sentence note) only for API/loaded-data boundaries (requests, env, files, `.khi`, logs, decoded payloads), Go idioms (`err != nil`, `ok`, lookup miss, lazy init, `xs[0]`, skipping I/O or locking), or documented optional params/fields with distinct meaning.

## Verification

- Run `CODEQUALITY_DECISIONS=true go run ./scripts/codequality check --speed=fast --filter=advisory --decisions --decisions-rules=go_code_quality` and `go test -race -count=1 ./<pkg>/...`.
