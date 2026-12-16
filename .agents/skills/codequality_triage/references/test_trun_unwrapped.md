# `test_trun_unwrapped`

## Why This Rule Exists

Unwrapping `t.Run` subtests inline into the enclosing `Test*` body loses per-scenario failure reporting and concentrates branching into one top-level test body.

## Common Causes and How to Respond

### Subtests were unwrapped to work around `trun_cognitive`

Restore focused `t.Run` subtests backed by a declarative `testCases := []struct{...}` table with literal `want` structs, or split distinct contracts into separate `Test<Subject><Behavior>` functions.

### Shell `t.Run` wrapper intentionally split into standalone `Test*` functions

When removing a redundant single-case `t.Run` or splitting independent `t.Run` blocks (with no shared setup) into separate top-level `Test<Subject>_<Behavior>` functions leaves each test concise and well within `test_entry_cognitive`, **Retain** the simplification and note the cleanup briefly for reviewers.

## Verification

- Run `make qa-fast BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.
