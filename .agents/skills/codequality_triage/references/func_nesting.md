# `func_nesting`

## Why This Rule Exists

Deeply nested control flow buries loop invariants, early exits, and error handling inside multiple indentation levels, making state transitions difficult to trace.

## Common Causes and How to Respond

### Positive-condition `if` wrapping a function or loop body

Flip precondition checks into early `return` or `continue` guards so the primary logic moves left to a flatter level.

### Nested loops or complex branches inside a loop

Extract the inner loop or branch body into a cohesive helper function or receiver method named after the per-item operation.

### Chained `if` inside `else` blocks

Flatten mutually exclusive checks into an `else if` ladder (which stays at the same nesting level) or a tagless `switch`.

### External protocol or flat dispatcher

When an external schema or flat dispatcher hits a `HARD_LIMIT`, document it with `// CODEQUALITY_ALLOW(func_nesting, dispatch): <reason>` (or `protocol`). For a legacy `RATCHET_REGRESSION`, refactor until `after <= before`.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.
