# `func_nesting`

- **Category**: Blocking AST (`MUSTFIX` / `RATCHET_REGRESSION`)
- **Scope**: Go production functions and methods
- **Threshold / Trigger**: Maximum control-flow nesting depth `<= 4` (legacy functions above `4` enforce `after <= before`)

## What This Rule Checks

Measures the maximum depth of nested control-flow structures (`if`, `for`, `switch`, `select`, closures) in a touched Go production function. Keeping nesting shallow makes state transitions and edge cases easy to trace.

## General Remediation Techniques

1. **Invert preconditions into early `return` or `continue` guards**: Replace nested `if ok { ... }` blocks with `if !ok { continue }` or `if !ok { return ... }` so the remaining body moves one level left.
2. **Extract inner loop or branch bodies**: Move the body of an inner `for` loop or complex `switch` case into a named domain helper or receiver method with `<= 5` parameters.
3. **Flatten chained conditions with `else if` or `switch`**: Use a tagless `switch` or flat `else if` sequence when choosing among mutually exclusive cases (`else if` keeps nesting flat).
4. **Use helper iterators or pre-filtering**: Filter inputs into a clean slice or skip ineligible elements at the start of the loop before running core processing.

## When to Retain or Escalate

- **Blocking resolution**: Refactor compliant functions to nesting depth `<= 4` and legacy functions to `after <= before`.
- **Permitted `HARD_LIMIT` directive categories**: `dispatch` or `protocol` on `HARD_LIMIT` findings only when an external schema or flat dispatcher requires deeper structure. Legacy `RATCHET_REGRESSION` findings always require refactoring to `after <= before`.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.
