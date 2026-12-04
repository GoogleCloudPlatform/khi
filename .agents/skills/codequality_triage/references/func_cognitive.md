# `func_cognitive`

## Why This Rule Exists

Deeply nested branches and compound boolean chains force readers to hold many active conditions in memory at once, making edge-case bugs and subtle regressions easy to miss during review.

## Common Causes and How to Respond

### Nested precondition or error guards

Invert preconditions into early `return` or `continue` statements so the main path stays at top-level indentation. Simple early-return error guards add minimal complexity and keep nesting flat.

### Many sequential fallible steps

When a function performs a long sequence of `if err != nil` checks during setup or assembly, group them behind a small error-latching builder struct that stores the first error and checks it once at the end:

```go
type buildSteps struct {
  err error
}

func (s *buildSteps) run(step func() error) {
  if s.err == nil {
    s.err = step()
  }
}
```

### Multiple distinct phases in one function

Split cohesive pipeline stages (such as parsing, validation, transformation, and rendering) into named helper functions or receiver methods, keeping each helper's parameter count small.

### Repetitive condition chains or dense boolean predicates

Replace repetitive `if`/`else` selection with a package-level lookup map or slice table, and extract multi-clause `&&` / `||` conditions into a domain-named predicate function (`isEligibleTarget(...)`).

### Flat enum, token, or protocol dispatcher

When a flat `switch` mirrors an external schema or opcode table and hits a `HARD_LIMIT`, document it with `// CODEQUALITY_ALLOW(func_cognitive, dispatch): <reason>` (or `protocol`). For a legacy `RATCHET_REGRESSION`, refactor until complexity returns to `after <= before`.

## Verification

- Run `make qa-fast-must BASE=<BASE_REV> QA_LANG=go` and `go test -race -count=1 ./<pkg>/...`.
