# `param_nil_check_added`

- **Category**: Diff Advisory (`ADVISORY`, runs in `qa-fast-advisory`)
- **Scope**: Go production functions and methods (`*.go`, excluding `*_test.go`)
- **Threshold / Trigger**: Newly added nil comparison (`== nil` / `!= nil`) on a receiver or non-`error` parameter exceeding the per-function base count (excludes fail-fast `if x == nil { panic(...) }` guards)

## What This Rule Checks

Flags newly added nil checks on Go function receivers and non-error parameters. In KHI's integrated monorepo, checking a receiver or parameter for `nil` signals that `nil` is a meaningful, supported input contract rather than a defensive fallback for hypothetical callers (see `backward-compatibility-policy`).

## General Remediation Techniques

1. **Remove speculative defensive nil checks and their dedicated nil-only tests**: When all internal callers supply a valid non-nil receiver or parameter, delete the speculative `if x == nil` guard together with any nil-input unit tests written solely to cover that guard.
2. **Use a fail-fast `panic(...)` at construction boundaries when enforcing a strict invariant**: If an internal constructor requires a non-nil collaborator and wants immediate bug detection, check `if dep == nil { panic("dep is required") }` (fail-fast panic-only guards are already recognized and excluded by this check).
3. **Document `nil` explicitly in GoDoc when `nil` is a genuine contract**: When `nil` carries real domain meaning (such as an optional hook, optional `ReadBaseFile`, or optional `*token.FileSet` during baseline counting), keep the check, state the exact `nil` behavior in the function's GoDoc comment, and test that documented behavior.

## When to Retain or Escalate

- **Retain (`PASS` / `NO_ACTION`)**: Retain when `nil` is an explicit, intentional part of the function's contract documented in GoDoc (for example, an optional callback or optional `fset` passed as `nil` by an existing caller) and cite the caller and GoDoc contract concisely for reviewers.

## Verification

- Run `make qa-fast-advisory BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.
