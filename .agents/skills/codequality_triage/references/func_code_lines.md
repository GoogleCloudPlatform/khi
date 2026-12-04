# `func_code_lines`

- **Category**: Blocking AST (`MUSTFIX` / `RATCHET_REGRESSION`)
- **Scope**: Go production functions and methods
- **Threshold / Trigger**: Non-blank, non-comment code lines `<= 60` (legacy functions above `60` enforce `after <= before`)

## What This Rule Checks

Counts executable code lines inside a touched Go production function while already excluding comments and blank lines. Keeping functions under 60 code lines encourages single-level abstraction and clear pipeline decomposition.

## General Remediation Techniques

1. **Split distinct pipeline phases**: Separate input parsing, validation, core transformation, and output assembly into cohesive helper functions or receiver methods (`<= 5` parameters each).
2. **Keep GoDoc and explanatory comments intact**: Comments are excluded from this count; preserve full GoDoc comments and meaningful inline explanations while splitting code.
3. **Promote static configuration to package-level declarations**: Move large constant lookup tables, template definitions, or option maps out of the function body into package-level `var` or `const` blocks.
4. **Attach cohesive helpers as receiver methods**: When several phases read the same state, define unexported methods on the existing struct or a small local context struct to keep parameter lists short.

## When to Retain or Escalate

- **Blocking resolution**: Refactor compliant functions to `<= 60` code lines and legacy functions to `after <= before`.
- **Permitted `HARD_LIMIT` directive categories**: `dispatch` or `protocol` on `HARD_LIMIT` findings when an irreducible flat dispatcher or protocol handler legitimately spans more lines. Legacy `RATCHET_REGRESSION` findings always require refactoring to `after <= before`.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.
