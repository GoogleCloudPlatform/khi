# `func_results`

- **Category**: Blocking AST (`MUSTFIX` / `RATCHET_REGRESSION`)
- **Scope**: Go production functions and methods
- **Threshold / Trigger**: Return value count `<= 3` (legacy functions above `3` enforce `after <= before`)

## What This Rule Checks

Counts positional return values on a touched Go production function or method. Returning more than three positional values makes call sites hard to read and prone to swapping values of identical types.

## General Remediation Techniques

1. **Return a named result struct plus `error`**: Bundle related return values into a descriptive struct (for example, `(ParseResult, error)` or `(diffSummary, bool)`) so callers read explicit field names.
2. **Mutate a dedicated accumulator or receiver**: For internal multi-step builders, store intermediate results directly on the accumulator struct and return only `error` or a summary struct.
3. **Update all internal call sites directly**: Per `backward-compatibility-policy`, replace the signature cleanly and adapt every caller in the same change.

## When to Retain or Escalate

- **Blocking resolution**: Refactor compliant functions to `<= 3` return values and legacy functions to `after <= before`.
- **Permitted `HARD_LIMIT` directive categories**: `protocol` on `HARD_LIMIT` findings when an external interface contract dictates the exact return tuple.
- **Ask User (`NEEDS_USER_APPROVAL`)**: When changing a pre-existing exported signature affects out-of-scope callers, ask the user before broadening scope.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go` and `go build ./...`.
