# `test_assertion_weakened`

## Why This Rule Exists

Narrowing output checks or discarding call return values (`_ = fn(...)`) weakens verification so behavioral regressions can pass unnoticed.

## Common Causes and How to Respond

### Output verification narrowed or return value discarded (`_ = fn(...)`)

Restore full verification using `cmp.Diff(tc.want, got)` for Go structs, slices, maps, and multiline strings, `==`/`!=` for single Go scalars, `expect(got).toEqual(want)` for TypeScript objects, and explicit error or return-value inspection instead of `_ = fn(...)`.

### Repeated assertions extracted into a helper

Keep every original check inside a clearly named `t.Helper()` assertion function (such as `assertTimelineEquals`) and **Retain** the advisory once full assertion strength is preserved.

### Field-by-field scalar checks replaced by one whole-struct `cmp.Diff`

When a single whole-struct `cmp.Diff(tc.want, got)` replaces multiple field-level checks with equal or stronger verification—or when `_ = ...` intentionally ignores a cleanup return on a temp mock—**Retain** the advisory and note the reason briefly for reviewers.

### Pre-existing assertion from `main` needs intentional narrowing

Because narrowing a pre-existing assertion from `main` carries high regression risk, pause and **Ask User** for explicit approval before narrowing it.

## Verification

- Run `make qa-fast-advisory BASE=<BASE_REV>` and `go test -race -count=1 ./<pkg>/...` (or `make test-web`).
