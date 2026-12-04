# `test_assertion_weakened`

- **Category**: Diff Advisory (`ADVISORY`, runs in `qa-fast-advisory`)
- **Scope**: Go `*_test.go` and TypeScript `*.spec.ts` files compared against the base revision
- **Threshold / Trigger**: Fewer `cmp.Diff`/`cmp.Equal`, `toEqual`/`toStrictEqual`, `expect()`, or total testing assertions outside helper extraction or table consolidation, or a newly added full return-value discard `_ = fn(...)` in Go tests

## What This Rule Checks

Detects diffs that reduce assertion strength in modified tests or newly discard the full return value of a function call (`_ = fn(...)`), ensuring every meaningful output and error continues to be verified.

## General Remediation Techniques

1. **Restore full output verification**: Use `cmp.Diff(tc.want, got)` for structs, slices, maps, and multiline strings (Go), `==`/`!=` for single scalars (Go), and `expect(got).toEqual(want)` (TypeScript) so every field and invariant stays checked.
2. **Inspect returned errors and values cleanly**: Replace `_ = fn(...)` with `if err := fn(...); err != nil { t.Fatalf(...) }` or capture and assert the returned value directly.
3. **Extract a shared assertion helper when deduplicating checks**: Move repeated multi-line checks into a clearly named `t.Helper()` assertion function (for example, `assertTimelineEquals(t, want, got)`) that preserves every assertion.

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Retain when full-struct `cmp.Diff` replaced multiple field-by-field scalar checks with equal or stronger verification, or when a `_ = ...` discard intentionally ignores a non-essential return value (such as cleanup on a temp mock) and is documented clearly.
- **Ask User (`NEEDS_USER_APPROVAL`)**: Pause and ask the user before narrowing any pre-existing assertion from `main`.

## Verification

- Run `make qa-fast-advisory BASE=<BASE_REV>` and `go test -race -count=1 ./<pkg>/...` (or `make test-web`).
